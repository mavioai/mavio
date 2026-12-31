package geodata

import "math"

const base32Chars = "0123456789bcdefghjkmnpqrstuvwxyz"

// EncodeGeohash encodes WGS84 (lat, lon) to a Geohash string of length
// precision (clamped to 1..12).
func EncodeGeohash(lat, lon float64, precision int) string {
	if precision < 1 {
		precision = 1
	}
	if precision > 12 {
		precision = 12
	}
	latMin, latMax := -90.0, 90.0
	lonMin, lonMax := -180.0, 180.0
	var out [12]byte
	even := true
	bit := 0
	ch := 0
	idx := 0
	for idx < precision {
		if even {
			mid := (lonMin + lonMax) / 2
			if lon >= mid {
				ch |= 1 << (4 - bit)
				lonMin = mid
			} else {
				lonMax = mid
			}
		} else {
			mid := (latMin + latMax) / 2
			if lat >= mid {
				ch |= 1 << (4 - bit)
				latMin = mid
			} else {
				latMax = mid
			}
		}
		even = !even
		if bit < 4 {
			bit++
		} else {
			out[idx] = base32Chars[ch]
			idx++
			bit = 0
			ch = 0
		}
	}
	return string(out[:precision])
}

// HaversineKm returns the great-circle distance in kilometers between two
// WGS84 coordinates.
func HaversineKm(lat1, lon1, lat2, lon2 float64) float64 {
	const earthRadiusKm = 6371.0088
	rLat1 := lat1 * math.Pi / 180
	rLat2 := lat2 * math.Pi / 180
	dLat := (lat2 - lat1) * math.Pi / 180
	dLon := (lon2 - lon1) * math.Pi / 180
	a := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(rLat1)*math.Cos(rLat2)*math.Sin(dLon/2)*math.Sin(dLon/2)
	c := 2 * math.Atan2(math.Sqrt(a), math.Sqrt(1-a))
	return earthRadiusKm * c
}

// ValidCoords reports whether (lat, lon) are valid non-null WGS84 coordinates
// (rejecting NaN, Inf, out-of-range and Null Island (0, 0)).
func ValidCoords(lat, lon float64) bool {
	if math.IsNaN(lat) || math.IsNaN(lon) || math.IsInf(lat, 0) || math.IsInf(lon, 0) {
		return false
	}
	if lat < -90 || lat > 90 || lon < -180 || lon > 180 {
		return false
	}
	// Null Island (0, 0) is almost always an uninitialized GPS sensor.
	if math.Abs(lat) < 1e-6 && math.Abs(lon) < 1e-6 {
		return false
	}
	return true
}
