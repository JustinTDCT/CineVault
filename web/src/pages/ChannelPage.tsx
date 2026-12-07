import { useCallback, useContext, useEffect, useState } from "react";
import { api, type Channel, type NowPlaying } from "../api";
import { ChannelPlayer } from "../components/ChannelPlayer";
import { LibrariesContext } from "../components/Overlays";
import { toast } from "../components/Toast";
import { channelLetters, clock, entryEnd, entryTitle, rulesSummary, scopeLabel, sizeLine, togglePin, useChannels } from "../channels";
import { linkTo, navigate } from "../router";

/** A channel's page: what's on now and next, Watch live or On demand, and
 *  (for its maker) Edit. ?watch=live or ?watch=ondemand opens the player. */
export function ChannelPage({ channelId }: { channelId: number }) {
  const libraries = useContext(LibrariesContext) ?? [];
  const { reload } = useChannels();
  const [channel, setChannel] = useState<Channel | null>(null);
  const [now, setNow] = useState<NowPlaying | null>(null);
  const [problem, setProblem] = useState("");
  const watch = new URLSearchParams(location.search).get("watch");
  const [playing, setPlaying] = useState<"live" | "ondemand" | null>(watch === "live" || watch === "ondemand" ? watch : null);

  const load = useCallback(() => {
    api.channel(channelId).then(
      (c) => {
        setChannel(c);
        setProblem("");
      },
      (e: Error) => setProblem(e.message),
    );
    api.channelNow(channelId).then(setNow, () => {});
  }, [channelId]);
  useEffect(load, [load]);
  // Keep Now and Next current while the page is open.
  useEffect(() => {
    const t = window.setInterval(() => api.channelNow(channelId).then(setNow, () => {}), 30_000);
    return () => window.clearInterval(t);
  }, [channelId]);

  if (problem) {
    return (
      <div className="cv-notice cv-notice--error" role="alert">
        <p>{problem}</p>
      </div>
    );
  }
  if (!channel) return <p className="cv-caption">Loading…</p>;

  const act = async (run: () => Promise<unknown>, done: string, then?: () => void) => {
    try {
      await run();
      toast(done);
      reload();
      then?.();
    } catch (e) {
      toast((e as Error).message, true);
    }
  };

  return (
    <section className="channel-page" aria-label={channel.name}>
      <header className="channel-head">
        <div className="channel-logo" aria-hidden="true">
          {channelLetters(channel.name)}
        </div>
        <div>
          <p className="cv-eyebrow">Channel {channel.number}</p>
          <h1 className="cv-page-title">{channel.name}</h1>
          <p className="cv-sub">
            {scopeLabel(channel)} · {sizeLine(channel)}
            {channel.rating ? (
              <>
                {" · "}
                <span className="cv-rating">{channel.rating}</span>
              </>
            ) : null}
          </p>
          <p className="cv-caption">{rulesSummary(channel.rules, libraries)}</p>
        </div>
      </header>
      <div className="cv-actions channel-actions">
        <button type="button" className="cv-btn cv-btn--primary" onClick={() => setPlaying("live")} disabled={!channel.item_count}>
          Watch live
        </button>
        <button type="button" className="cv-btn" onClick={() => setPlaying("ondemand")} disabled={!channel.item_count}>
          On demand
        </button>
        {channel.editable ? (
          <a className="cv-btn" {...linkTo(`/channels/${channel.id}/edit`)}>
            Edit…
          </a>
        ) : null}
        <button
          type="button"
          className="cv-btn"
          onClick={() =>
            togglePin(channel, () => {
              reload();
              load();
            }, toast)
          }
        >
          {channel.pinned ? "Unpin from side menu" : "Pin to side menu"}
        </button>
        <button type="button" className="cv-btn" onClick={() => act(() => api.copyChannel(channel.id).then((c) => navigate(`/channels/${c.id}/edit`)), "Copied: it's yours to change.")}>
          Make a copy
        </button>
        {channel.added ? (
          <button type="button" className="cv-btn" onClick={() => act(() => api.channelMember(channel.id, ""), `${channel.name} is off your list.`, () => navigate("/guide"))}>
            Remove from my channels
          </button>
        ) : null}
        {channel.scope === "server" && !channel.hidden ? (
          <button type="button" className="cv-btn" onClick={() => act(() => api.channelMember(channel.id, "hidden"), `${channel.name} is hidden. Settings → Channels shows it again.`, () => navigate("/guide"))}>
            Hide
          </button>
        ) : null}
      </div>

      <h2 className="cv-section-title">On now</h2>
      {now?.now ? (
        <ul className="channel-schedule">
          <li className="is-now">
            <span className="channel-schedule__time">
              {clock(now.now.start)}–{clock(entryEnd(now.now))}
            </span>
            <a {...linkTo(`/libraries/${now.now.library_id}/titles/${now.now.title_id}`)}>{entryTitle(now.now)}</a>
          </li>
          {now.next.map((e) => (
            <li key={e.start}>
              <span className="channel-schedule__time">{clock(e.start)}</span>
              <a {...linkTo(`/libraries/${e.library_id}/titles/${e.title_id}`)}>{entryTitle(e)}</a>
            </li>
          ))}
        </ul>
      ) : (
        <p className="cv-sub">{now?.empty || (channel.item_count ? "Building the schedule…" : "Nothing matches this channel's rules yet.")}</p>
      )}

      {playing ? (
        <ChannelPlayer
          key={channel.id}
          channel={channel}
          mode={playing}
          onClose={() => {
            setPlaying(null);
            history.replaceState(null, "", `/channels/${channel.id}`);
            load();
          }}
          onSwitch={(c, mode) => navigate(`/channels/${c.id}?watch=${mode}`)}
        />
      ) : null}
    </section>
  );
}
