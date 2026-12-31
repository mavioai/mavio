package geodata

// countryPoly defines a coarse polygon (lon, lat vertices) for offline country
// fallback when coordinates are >150 km from any known city (e.g. deserts,
// plateaus, national parks).
type countryPoly struct {
	code string
	ring [][2]float64 // [lon, lat]
}

// pointInPoly uses ray casting to test if (lon, lat) lies inside ring.
func pointInPoly(lon, lat float64, ring [][2]float64) bool {
	n := len(ring)
	if n < 3 {
		return false
	}
	inside := false
	j := n - 1
	for i := 0; i < n; i++ {
		xi, yi := ring[i][0], ring[i][1]
		xj, yj := ring[j][0], ring[j][1]
		if (yi > lat) != (yj > lat) {
			xIntersect := (xj-xi)*(lat-yi)/(yj-yi) + xi
			if lon < xIntersect {
				inside = !inside
			}
		}
		j = i
	}
	return inside
}

func lookupCountryFallback(lat, lon float64) (Place, bool) {
	for _, cp := range coarseCountryPolys {
		if pointInPoly(lon, lat, cp.ring) {
			en, zh := countryName(cp.code)
			return Place{
				Country:     en,
				CountryZH:   zh,
				CountryCode: cp.code,
				Lat:         lat,
				Lon:         lon,
			}, true
		}
	}
	return Place{}, false
}

// coarseCountryPolys holds simplified Natural Earth-derived polygons for major
// landmasses so remote wilderness photos still receive a country attribution.
var coarseCountryPolys = []countryPoly{
	// Japan
	{code: "JP", ring: [][2]float64{{128.5, 30.0}, {132.0, 34.5}, {136.5, 37.5}, {141.5, 45.6}, {146.0, 44.0}, {141.5, 35.5}, {135.0, 33.0}, {130.0, 30.5}}},
	// South Korea
	{code: "KR", ring: [][2]float64{{125.5, 33.0}, {129.6, 35.0}, {129.5, 38.6}, {126.0, 38.0}}},
	// Taiwan
	{code: "TW", ring: [][2]float64{{119.8, 21.8}, {122.2, 22.5}, {122.1, 25.4}, {120.8, 25.3}, {120.0, 23.0}}},
	// China (mainland + Hainan)
	{code: "CN", ring: [][2]float64{
		{73.5, 39.5},
		{80.0, 44.5},
		{87.5, 49.2},
		{96.0, 44.5},
		{108.0, 42.5},
		{119.5, 49.8},
		{122.0, 53.5},
		{134.8, 48.4},
		{131.0, 42.5},
		{124.2, 39.8},
		{122.7, 37.4},
		{122.0, 30.5},
		{120.5, 27.0},
		{117.0, 23.5},
		{113.5, 21.8},
		{108.5, 18.0},
		{106.5, 22.8},
		{101.0, 21.2},
		{97.5, 24.5},
		{92.0, 27.8},
		{85.0, 28.0},
		{79.0, 32.5},
		{74.5, 36.5},
	}},
	// Contiguous United States
	{code: "US", ring: [][2]float64{
		{-124.8, 48.5},
		{-95.0, 49.0},
		{-83.0, 46.0},
		{-67.0, 47.4},
		{-70.0, 41.5},
		{-75.5, 35.2},
		{-80.0, 25.2},
		{-82.5, 27.5},
		{-90.0, 29.0},
		{-97.2, 25.9},
		{-104.5, 29.5},
		{-117.2, 32.5},
		{-124.5, 40.5},
	}},
	// Alaska (US)
	{code: "US", ring: [][2]float64{{-168.0, 54.0}, {-141.0, 60.0}, {-141.0, 70.0}, {-166.0, 71.5}, {-168.0, 65.0}}},
	// Canada
	{code: "CA", ring: [][2]float64{
		{-141.0, 60.0},
		{-141.0, 70.0},
		{-95.0, 74.0},
		{-62.0, 68.0},
		{-52.5, 47.0},
		{-66.0, 44.5},
		{-83.0, 42.0},
		{-95.0, 49.0},
		{-125.0, 49.0},
		{-133.0, 54.5},
	}},
	// Australia
	{code: "AU", ring: [][2]float64{
		{113.0, -22.0},
		{122.0, -17.0},
		{131.0, -11.5},
		{142.5, -10.7},
		{153.6, -28.0},
		{150.0, -37.5},
		{146.0, -43.7},
		{138.0, -36.0},
		{129.0, -31.8},
		{115.0, -34.5},
	}},
	// New Zealand
	{code: "NZ", ring: [][2]float64{{166.2, -46.8}, {174.5, -41.5}, {178.6, -37.5}, {172.6, -34.4}, {170.0, -43.0}}},
	// United Kingdom
	{code: "GB", ring: [][2]float64{{-6.0, 49.9}, {1.8, 51.3}, {1.8, 52.8}, {-1.8, 59.0}, {-7.5, 58.2}, {-8.2, 54.5}}},
	// France (Metropolitan)
	{code: "FR", ring: [][2]float64{{-4.8, 48.5}, {2.5, 51.1}, {8.2, 49.0}, {7.6, 43.7}, {3.2, 42.4}, {-1.8, 43.3}}},
	// Germany
	{code: "DE", ring: [][2]float64{{5.9, 51.0}, {8.5, 55.1}, {14.5, 54.0}, {15.0, 50.8}, {13.8, 47.5}, {7.5, 47.5}}},
	// Italy
	{code: "IT", ring: [][2]float64{{6.6, 45.9}, {13.8, 46.5}, {18.5, 40.0}, {15.6, 36.6}, {12.4, 37.8}, {8.0, 43.8}}},
	// Spain
	{code: "ES", ring: [][2]float64{{-9.3, 43.8}, {3.3, 42.4}, {0.5, 38.0}, {-5.6, 36.0}, {-7.4, 37.2}, {-6.5, 41.8}}},
	// Switzerland
	{code: "CH", ring: [][2]float64{{5.95, 46.2}, {7.5, 47.6}, {10.5, 47.5}, {10.4, 46.5}, {8.9, 45.8}}},
	// Iceland
	{code: "IS", ring: [][2]float64{{-24.5, 63.4}, {-13.5, 64.5}, {-14.5, 66.6}, {-24.0, 66.2}}},
	// Norway
	{code: "NO", ring: [][2]float64{{4.6, 58.0}, {11.5, 59.0}, {15.5, 65.0}, {31.1, 70.3}, {25.0, 71.2}, {10.0, 64.0}}},
	// Russia
	{code: "RU", ring: [][2]float64{
		{28.0, 55.0},
		{32.0, 69.5},
		{68.0, 73.0},
		{105.0, 77.5},
		{179.0, 68.0},
		{160.0, 52.0},
		{135.0, 43.0},
		{119.5, 50.0},
		{87.5, 49.2},
		{70.0, 54.0},
		{47.0, 46.0},
		{38.0, 44.5},
	}},
	// India
	{code: "IN", ring: [][2]float64{{68.2, 23.5}, {74.0, 35.5}, {79.5, 31.5}, {88.5, 27.5}, {97.4, 28.0}, {93.0, 22.0}, {86.0, 20.0}, {77.5, 8.1}, {72.8, 19.0}}},
	// Thailand
	{code: "TH", ring: [][2]float64{{97.5, 19.8}, {105.6, 15.0}, {102.5, 12.0}, {101.8, 5.6}, {98.3, 7.5}, {98.5, 15.0}}},
	// Vietnam
	{code: "VN", ring: [][2]float64{{102.2, 22.5}, {108.0, 21.5}, {109.5, 12.5}, {105.0, 8.6}, {104.5, 10.5}, {106.5, 16.5}}},
	// Brazil
	{code: "BR", ring: [][2]float64{{-73.9, -7.0}, {-60.0, 5.2}, {-49.0, 1.5}, {-34.8, -7.0}, {-40.0, -22.5}, {-53.5, -33.7}, {-57.5, -20.0}, {-68.0, -11.0}}},
	// Mexico
	{code: "MX", ring: [][2]float64{{-117.1, 32.5}, {-97.2, 25.9}, {-96.0, 18.5}, {-86.7, 21.5}, {-92.2, 14.5}, {-105.5, 20.5}, {-114.5, 31.5}}},
}
