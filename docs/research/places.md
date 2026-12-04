# Place names for pictures

`internal/places/data/` holds CineVault's built-in copy of GeoNames, so a
picture's GPS position is named (nearest town within 50 km) without being
sent anywhere. Built on 4 Dec 2026 from npm packages:

- `cities.json` 1.1.67 (GeoNames: places with more than 1,000 people or
  seats of administrative divisions, about 172,000; CC BY 4.0, credited in
  Settings → About)
- `countries-list` 3.4.1 (country names; MIT)

To rebuild (needs Node and Python):

```bash
mkdir /tmp/geo && cd /tmp/geo && npm pack cities.json countries-list
mkdir c cl && tar -xzf cities.json-*.tgz -C c && tar -xzf countries-list-*.tgz -C cl
python3 - <<'PY'
import json, gzip
cities = json.load(open('c/package/cities.json'))
a1 = {x['code']: x['name'] for x in json.load(open('c/package/admin1.json'))}
co = {k: v['name'] for k, v in json.load(open('cl/package/countries.min.json')).items()}
rows = [f"{c['name'].replace(chr(9), ' ')}\t{float(c['lat']):.4f}\t{float(c['lng']):.4f}\t{c['country']}\t{a1.get(c['country'] + '.' + c['admin1'], '')}" for c in cities]
gzip.open('cities.tsv.gz', 'wb', 9).write("\n".join(rows).encode())
gzip.open('countries.tsv.gz', 'wb', 9).write("\n".join(f"{k}\t{v}" for k, v in sorted(co.items())).encode())
PY
cp cities.tsv.gz countries.tsv.gz ~/cinevault/internal/places/data/
```
