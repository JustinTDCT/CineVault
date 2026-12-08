// Package places names where a photo was taken from its GPS position,
// without sending the position anywhere: the nearest town or city from a
// copy of GeoNames built into CineVault (data/NOTICE.md).
package places

import (
	"bufio"
	"bytes"
	"compress/gzip"
	_ "embed"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
)

//go:embed data/cities.tsv.gz
var citiesGz []byte

//go:embed data/countries.tsv.gz
var countriesGz []byte

// Place is a named place near a position.
type Place struct {
	City        string  `json:"city"`
	Region      string  `json:"region,omitempty"`
	Country     string  `json:"country"`
	CountryCode string  `json:"country_code"`
	DistanceKm  float64 `json:"distance_km"`
	// Lat and Lon are the town's own position (Search).
	Lat float64 `json:"lat,omitempty"`
	Lon float64 `json:"lon,omitempty"`
}

// Label is "City, Region, Country" without empty or repeated parts.
func (p Place) Label() string {
	var parts []string
	for _, s := range []string{p.City, p.Region, p.Country} {
		if s != "" && (len(parts) == 0 || parts[len(parts)-1] != s) {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, ", ")
}

type city struct {
	name, region, cc string
	lat, lon         float32
}

var (
	once      sync.Once
	grid      map[[2]int][]city
	countries map[string]string
	all       []city // every town, for Search
)

func cell(lat, lon float64) [2]int { return [2]int{int(math.Floor(lat)), int(math.Floor(lon))} }

func load() {
	grid = map[[2]int][]city{}
	countries = map[string]string{}
	read(countriesGz, func(f []string) {
		if len(f) == 2 {
			countries[f[0]] = f[1]
		}
	})
	read(citiesGz, func(f []string) {
		if len(f) != 5 {
			return
		}
		lat, err1 := strconv.ParseFloat(f[1], 64)
		lon, err2 := strconv.ParseFloat(f[2], 64)
		if err1 != nil || err2 != nil {
			return
		}
		c := cell(lat, lon)
		k := city{name: f[0], lat: float32(lat), lon: float32(lon), cc: f[3], region: f[4]}
		grid[c] = append(grid[c], k)
		all = append(all, k)
	})
}

func read(gz []byte, line func([]string)) {
	r, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		return
	}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		line(strings.Split(sc.Text(), "\t"))
	}
}

// MaxKm is how far the nearest place may be: a photo farther than this
// from any town (at sea, in the wilderness) gets no name.
const MaxKm = 50

// Near names the nearest town or city to a position, within MaxKm.
func Near(lat, lon float64) (Place, bool) {
	if math.IsNaN(lat) || math.IsNaN(lon) || lat < -90 || lat > 90 || lon < -180 || lon > 180 || (lat == 0 && lon == 0) {
		return Place{}, false
	}
	once.Do(load)
	best, bestKm := city{}, math.Inf(1)
	c := cell(lat, lon)
	for dy := -1; dy <= 1; dy++ {
		for dx := -1; dx <= 1; dx++ {
			x := c[1] + dx
			if x < -180 {
				x += 360
			} else if x >= 180 {
				x -= 360
			}
			for _, k := range grid[[2]int{c[0] + dy, x}] {
				if d := km(lat, lon, float64(k.lat), float64(k.lon)); d < bestKm {
					best, bestKm = k, d
				}
			}
		}
	}
	if bestKm > MaxKm {
		return Place{}, false
	}
	return Place{City: best.name, Region: best.region, Country: countries[best.cc], CountryCode: best.cc, DistanceKm: math.Round(bestKm*10) / 10}, true
}

// km is the great-circle distance between two positions.
func km(lat1, lon1, lat2, lon2 float64) float64 {
	const r = 6371.0
	rad := math.Pi / 180
	dlat, dlon := (lat2-lat1)*rad, (lon2-lon1)*rad
	a := math.Sin(dlat/2)*math.Sin(dlat/2) + math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Sin(dlon/2)*math.Sin(dlon/2)
	return 2 * r * math.Asin(math.Min(1, math.Sqrt(a)))
}

// Search finds towns whose name starts with q (any case, accents as
// typed), whole-name matches first, at most limit: for setting a picture's
// place by hand.
func Search(q string, limit int) []Place {
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" || limit <= 0 {
		return nil
	}
	once.Do(load)
	var exact, starts []Place
	for _, k := range all {
		n := strings.ToLower(k.name)
		if !strings.HasPrefix(n, q) {
			continue
		}
		p := Place{City: k.name, Region: k.region, Country: countries[k.cc], CountryCode: k.cc, Lat: float64(k.lat), Lon: float64(k.lon)}
		if n == q {
			exact = append(exact, p)
		} else if len(starts) < limit*4 {
			starts = append(starts, p)
		}
	}
	sort.SliceStable(starts, func(i, j int) bool { return strings.ToLower(starts[i].City) < strings.ToLower(starts[j].City) })
	out := append(exact, starts...)
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}
