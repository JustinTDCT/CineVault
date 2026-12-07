# Test server: cinevault (GPU transcoding)

Set up 26 Nov 2026. A headless Ubuntu VM on Hyper-V, with an NVIDIA A2 passed through for hardware transcoding.

## Summary

| Item | Value |
|---|---|
| Hostname | `cinevault` |
| Address | `10.150.125.60` (static). Web interface: http://10.150.125.60:8456/; HTTPS (when Settings → Remote access is on): https://10.150.125.60:8443/ |
| Hypervisor | Hyper-V on Windows Server, Generation 2 VM named `CineVault` |
| OS | Ubuntu 26.04 LTS Server ("resolute"), headless |
| GPU | NVIDIA A2, 16 GB (GA107GL, PCI ID `10DE:25B6`), passed through with Discrete Device Assignment |
| GPU address in guest | `3244:00:00.0` (a Hyper-V synthetic PCI domain, which is normal) |
| Driver | `nvidia-driver-580-server-open`, 580.196.07 (4 Dec 2026), CUDA 13.0; kept out of automatic updates |
| Video libraries | `libnvidia-encode-580-server`, `libnvidia-decode-580-server` |
| FFmpeg | 8.0.1 (Ubuntu package), with `h264_nvenc`, `hevc_nvenc` and CUDA hardware decoding |
| Persistence mode | Enabled, survives reboots |

## Remote access (HTTPS)

Set in the web app, Settings → Remote access (spec `docs/specs/remote-access.md`). CineVault itself listens on:

| Port | For |
|---|---|
| 8456 | Plain HTTP, home network only |
| 8443 | HTTPS (the router forwards the outside port, often 443, here) |
| 8480 | Only with the port-80 check (Advanced): Let's Encrypt's check (the router forwards outside port 80 here); everything else on it is sent to HTTPS. The default DNS check needs no port 80. |

If the VM's firewall is on (`sudo ufw status`), let HTTPS in: `sudo ufw allow 8443/tcp` (and `sudo ufw allow 8480/tcp` only for the port-80 check). Opening the router's port by UPnP or NAT-PMP also needs outgoing UDP to 239.255.255.250:1900 and the router's port 5351, and the replies back. On 7 Dec the owner forwarded outside 8443 → 10.150.125.60:8443 by hand and made `home.cine-vault.tv` an A record to the static address; port 80 is not forwarded. Certificates are kept in `~/.local/share/cinevault/tls/` (mode 600).

## A2 capabilities relevant to CineVault

- **Decode (NVDEC):** H.264, HEVC, AV1, VP9 and others.
- **Encode (NVENC):** H.264 and HEVC only. FFmpeg lists `av1_nvenc`, but the A2's hardware can't encode AV1, so CineVault must not offer AV1 output on this card.
- **Concurrent sessions:** no consumer-style NVENC session limit, because it's a data-center card.

## Baseline benchmark

Run 26 Nov 2026 on a synthetic 4K test pattern encoded to HEVC:

```bash
ffmpeg -hide_banner -f lavfi -i testsrc2=size=3840x2160:rate=24 -t 30 \
  -c:v hevc_nvenc -preset p4 -b:v 20M -f null -
```

Result: **90 fps, 3.73× real time** (720 frames in 8.0 s).

This is a floor. The CPU generates the test frames and uploads them to the GPU. A full GPU pipeline (NVDEC → `scale_cuda` → NVENC), and the more common 4K → 1080p job, should both run faster. Re-measure with real media once CineVault's transcoder exists.

## Setup steps (for rebuilding)

### 1. Hyper-V host (PowerShell as Administrator)

The A2 was previously assigned to another VM, which was deleted. The GPU stayed dismounted from the host.

```powershell
# Find the GPU, which is still dismounted from the host
Get-VMHostAssignableDevice | Format-List InstanceID, LocationPath
$loc = (Get-VMHostAssignableDevice | Where-Object InstanceID -like "*VEN_10DE*").LocationPath
# LocationPath on this host: PCIROOT(AE)#PCI(0000)#PCI(0000)

$vm = "CineVault"
Stop-VM -Name $vm
Set-VM -Name $vm -AutomaticStopAction TurnOff
Set-VMMemory -VMName $vm -DynamicMemoryEnabled $false
Set-VM -Name $vm -GuestControlledCacheTypes $true -LowMemoryMappedIoSpace 3GB -HighMemoryMappedIoSpace 33280MB
Add-VMAssignableDevice -VMName $vm -LocationPath $loc
Start-VM -Name $vm
```

If the GPU isn't listed by `Get-VMHostAssignableDevice` (for example after a host rebuild), dismount it first:

```powershell
$gpu = Get-PnpDevice -PresentOnly | Where-Object { $_.InstanceId -like "PCI\VEN_10DE*" }
$loc = ($gpu | Get-PnpDeviceProperty DEVPKEY_Device_LocationPaths).Data[0]
Disable-PnpDevice -InstanceId $gpu.InstanceId -Confirm:$false
Dismount-VMHostAssignableDevice -LocationPath $loc -Force
```

**VM constraints from DDA:**
- static memory only
- no checkpoints
- automatic stop action must be TurnOff
- Secure Boot can stay on, with the "Microsoft UEFI Certificate Authority" template, because Ubuntu's driver modules are signed

### 2. Ubuntu guest

```bash
lspci | grep -i nvidia           # expect: NVIDIA Corporation GA107GL [A2 / A16]

sudo apt update && sudo apt full-upgrade -y
sudo ubuntu-drivers install --gpgpu nvidia:580-server-open
sudo apt install -y nvidia-utils-580-server
sudo reboot

nvidia-smi                       # expect: NVIDIA A2, 16380MiB, driver 580.x
```

**Encode and decode libraries.** The `--gpgpu` install doesn't include them, and without them FFmpeg fails with "Cannot load libnvidia-encode.so.1":

```bash
sudo apt install -y libnvidia-encode-580-server libnvidia-decode-580-server
ldconfig -p | grep -E 'libnvidia-encode|libnvcuvid'
```

**Persistence mode.** Ubuntu's `nvidia-persistenced` unit is static and passes `--no-persistence-mode`, so it needs a boot link and an override:

```bash
sudo systemctl add-wants multi-user.target nvidia-persistenced.service
sudo mkdir -p /etc/systemd/system/nvidia-persistenced.service.d
printf '[Service]\nExecStart=\nExecStart=/usr/bin/nvidia-persistenced --user nvidia-persistenced --verbose\n' \
  | sudo tee /etc/systemd/system/nvidia-persistenced.service.d/override.conf
sudo systemctl daemon-reload
sudo systemctl restart nvidia-persistenced
nvidia-smi --query-gpu=persistence_mode --format=csv   # expect: Enabled
```

**Keep the driver out of automatic updates.** On 4 Dec 2026 unattended-upgrades moved the driver libraries from 580.178 to 580.196 while the old kernel module was still loaded. `nvidia-smi` then said "Driver/library version mismatch", the GPU encoders stopped working, and CineVault fell back to converting on the CPU (the log's `encoders=libx264 listed_but_not_working=h264_nvenc,…`) until a reboot. So NVIDIA packages are left out of automatic updates; everything else still updates itself:

```bash
echo 'Unattended-Upgrade::Package-Blacklist { "nvidia-"; "libnvidia-"; };' | sudo tee /etc/apt/apt.conf.d/51cinevault-no-nvidia
```

To update the driver when it suits you: `sudo apt update && sudo apt upgrade`, then `sudo reboot`, then check `nvidia-smi` and that CineVault's start-up log has `gpu index=0 name="NVIDIA A2"` and `encoders=h264_nvenc@gpu0,…`.

**FFmpeg:**

```bash
sudo apt install -y ffmpeg
ffmpeg -hide_banner -encoders | grep nvenc   # h264_nvenc, hevc_nvenc (ignore av1_nvenc)
ffmpeg -hide_banner -hwaccels                # includes cuda
```

## Development tools (installed 26 Nov 2026)

| Tool | Version | Notes |
|---|---|---|
| Go | 1.27.4 | Official tarball in `/usr/local/go`; `PATH` set in `~/.profile` |
| Docker / Compose | 29.1.3 / 2.40.3 | Ubuntu packages `docker.io` and `docker-compose-v2`; user `jdube` is in the `docker` group |
| NVIDIA Container Toolkit | 1.20.2 | NVIDIA's apt repository, then `nvidia-ctk runtime configure --runtime=docker`. `docker run --rm --gpus all ubuntu nvidia-smi` shows the A2. |
| PostgreSQL | 18.7 | Container `cinevault-db`, volume `cinevault-pgdata`, bound to `127.0.0.1:5432` only |
| Node / npm | 22.22.1 / 9.2.0 | Ubuntu packages, for the web interface later |
| psql client | 18.6 | Ubuntu package `postgresql-client` |
| git | | Repo cloned to `~/cinevault`. Pushes use a repo deploy key with write access (`~/.ssh/id_ed25519`). |

**Database credentials** are in `~/.config/cinevault/db.env` (mode 600), with a random password generated at setup. `make run` reads this file. To recreate it and the container:

```bash
mkdir -p ~/.config/cinevault && chmod 700 ~/.config/cinevault
printf 'POSTGRES_USER=cinevault\nPOSTGRES_DB=cinevault\nPOSTGRES_PASSWORD=%s\n' "$(openssl rand -hex 24)" \
  > ~/.config/cinevault/db.env
chmod 600 ~/.config/cinevault/db.env

docker run -d --name cinevault-db --restart unless-stopped \
  --env-file ~/.config/cinevault/db.env \
  -v cinevault-pgdata:/var/lib/postgresql \
  -p 127.0.0.1:5432:5432 \
  postgres:18
```

**TMDb token** (for matching titles) is in `~/.config/cinevault/tmdb.env` (mode 600) as `CINEVAULT_TMDB_TOKEN=…`. `make run` loads it if the file exists. To create or replace it without the token entering shell history:

```bash
read -rsp 'TMDb read access token: ' T; echo
printf 'CINEVAULT_TMDB_TOKEN=%s\n' "$T" > ~/.config/cinevault/tmdb.env; unset T
chmod 600 ~/.config/cinevault/tmdb.env
```

**Comic Vine key** (for looking up comic series; optional) is in `~/.config/cinevault/comicvine.env` (mode 600) as `CINEVAULT_COMICVINE_KEY=…`. Get a free key at comicvine.gamespot.com/api (sign in, then the key is on that page). `make run` loads it if the file exists:

```bash
read -rsp 'Comic Vine API key: ' K; echo
printf 'CINEVAULT_COMICVINE_KEY=%s\n' "$K" > ~/.config/cinevault/comicvine.env; unset K
chmod 600 ~/.config/cinevault/comicvine.env
```

**Google Books key** (optional; the fallback for books and audiobooks Open Library doesn't have) is in `~/.config/cinevault/googlebooks.env` (mode 600) as `CINEVAULT_GOOGLE_BOOKS_KEY=…`. Without it Google Books shares an anonymous daily quota that is often used up ("Google Books: daily quota used up"). In Google Cloud Console: create a project, enable the Books API, then APIs & Services → Credentials → Create credentials → API key, restricted to the Books API. `make run` loads it if the file exists:

```bash
read -rsp 'Google Books API key: ' K; echo
printf 'CINEVAULT_GOOGLE_BOOKS_KEY=%s\n' "$K" > ~/.config/cinevault/googlebooks.env; unset K
chmod 600 ~/.config/cinevault/googlebooks.env
```

**Built-in keys for release builds** (decision 0004): `make release` reads `~/.config/cinevault/builtin-keys.env` (mode 600) with `BUILTIN_TMDB_TOKEN`, `BUILTIN_TVDB_KEY`, `BUILTIN_COMICVINE_KEY`, `BUILTIN_GOOGLE_BOOKS_KEY` and `BUILTIN_FANART_KEY`, and builds them into `bin/cinevault`. `make run` doesn't use it: the test server keeps its env files, and Settings → Metadata overrides either. Keys you set in Settings → Metadata are stored in the database's settings.

**TheTVDB key** (optional; turns on TheTVDB's DVD, absolute and other episode orders for shows) is in `~/.config/cinevault/tvdb.env` (mode 600) as `CINEVAULT_TVDB_KEY=…` (and `CINEVAULT_TVDB_PIN=…` for a user-supported key). Get one at thetvdb.com/api-information. `make run` loads it if the file exists:

```bash
read -rsp 'TheTVDB API key: ' K; echo
printf 'CINEVAULT_TVDB_KEY=%s\n' "$K" > ~/.config/cinevault/tvdb.env; unset K
chmod 600 ~/.config/cinevault/tvdb.env
```

Albums (MusicBrainz) and books and audiobooks (Open Library) need no key.

**CineVault Cache** URL and subscription token are in `~/.config/cinevault/cache.env` (mode 600) as `CINEVAULT_CACHE_URL=…` and `CINEVAULT_CACHE_TOKEN=…`. `make run` loads it if the file exists. Since 27 Nov 2026 the token can be saved in Settings → CineVault Cache instead; the variable, when set, wins. Without a token the server still shares its titles with the cache (Settings, "Help build the CineVault Cache").

**Downloaded subtitles** (from 6 Dec 2026): the media share is mounted read-only, so subtitles downloaded through Settings → Subtitles can't go beside the videos and are kept in `~/.local/share/cinevault/subtitles/v<file id>/` (`CINEVAULT_DATA_DIR` changes the folder). Back this folder up with the database: each file cost a download.

**Backups:** Hyper-V checkpoints don't work while the GPU is assigned. Use an offline copy of the VM's disk instead: stop the VM, copy its `.vhdx`, then start it again.

## To do

- [x] Install the NVIDIA Container Toolkit (done 26 Nov 2026).
- [ ] Benchmark a real full-GPU pipeline (4K HEVC source → 1080p H.264) and record concurrent stream capacity.
- [ ] Optional: `sudo apt autoremove` to clear the old 7.0.0-30 kernel packages.
