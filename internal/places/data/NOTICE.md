# Place names

`cities.tsv.gz` (name, latitude, longitude, country code, region) is built
from the `cities.json` package (version 1.1.67), whose data comes from the
GeoNames Gazetteer (https://www.geonames.org): every place with more than
1,000 people, or a seat of an administrative division. Licensed under
Creative Commons Attribution 4.0 (https://creativecommons.org/licenses/by/4.0/);
GeoNames is credited in CineVault's About page.

`countries.tsv.gz` (code, English name) is from the `countries-list` package
(version 3.4.1), MIT licence, Copyright (c) 2014 Annexare Studio.

Rebuild both with the script in `docs/research/places.md`.
