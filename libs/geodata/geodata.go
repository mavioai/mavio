package geodata

import (
	"bufio"
	"fmt"
	"io"
	"math"
	"os"
	"strconv"
	"strings"
)

// Place describes a reverse-geocoded city/region.
type Place struct {
	City        string
	CityZH      string
	State       string
	StateZH     string
	Country     string
	CountryZH   string
	CountryCode string
	Lat         float64
	Lon         float64
	DistanceKm  float64
}

// Localized returns (city, state, country) in the preferred language
// ("zh*" uses Chinese names when available, falling back to English).
func (p Place) Localized(lang string) (city, state, country string) {
	if strings.HasPrefix(strings.ToLower(lang), "zh") {
		city = p.CityZH
		if city == "" {
			city = p.City
		}
		state = p.StateZH
		if state == "" {
			state = p.State
		}
		country = p.CountryZH
		if country == "" {
			country = p.Country
		}
		return city, state, country
	}
	return p.City, p.State, p.Country
}

// Index performs fast offline nearest-city reverse geocoding using a 2-degree
// spatial grid bucket index, an optional GeoNames admin1 region map, and a
// coarse Natural Earth country-polygon fallback for remote coordinates.
type Index struct {
	cells  map[cellKey][]Place
	admin1 map[string]string
	maxKm  float64
}

type cellKey struct {
	latBin int
	lonBin int
}

// DefaultMaxDistanceKm is the maximum radius for attributing a coordinate to a
// nearby city (matching Immich's reverse geocoding cutoff).
const DefaultMaxDistanceKm = 150.0

// NewDefault returns an offline Index preloaded with built-in major world and
// Greater China cities.
func NewDefault() *Index {
	idx := &Index{
		cells:  make(map[cellKey][]Place, len(builtinCities)),
		admin1: make(map[string]string),
		maxKm:  DefaultMaxDistanceKm,
	}
	for _, p := range builtinCities {
		idx.add(p)
	}
	return idx
}

// LoadAdmin1File loads a GeoNames admin1CodesASCII.txt file ("CC.CODE\tName\tAsciiName\tID")
// so numeric admin1 codes in cities500.txt resolve to human-readable state/province names.
func (idx *Index) LoadAdmin1File(path string) (int, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, fmt.Errorf("geodata: open admin1 %s: %w", path, err)
	}
	defer f.Close()
	return idx.LoadAdmin1(f)
}

// LoadAdmin1 parses tab-separated GeoNames admin1CodesASCII records from r.
func (idx *Index) LoadAdmin1(r io.Reader) (int, error) {
	if idx.admin1 == nil {
		idx.admin1 = make(map[string]string)
	}
	sc := bufio.NewScanner(r)
	n := 0
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		cols := strings.Split(line, "\t")
		if len(cols) < 2 {
			continue
		}
		key := strings.ToUpper(strings.TrimSpace(cols[0]))
		name := strings.TrimSpace(cols[1])
		if len(cols) >= 3 && strings.TrimSpace(cols[2]) != "" {
			name = strings.TrimSpace(cols[2])
		}
		if key != "" && name != "" {
			idx.admin1[key] = name
			n++
		}
	}
	if err := sc.Err(); err != nil {
		return n, fmt.Errorf("geodata: read admin1: %w", err)
	}
	return n, nil
}

// LoadGeoNamesFile loads a standard tab-separated GeoNames cities500.txt (or
// cities1000.txt) file into the index, merging with built-in Chinese aliases.
func (idx *Index) LoadGeoNamesFile(path string) (int, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, fmt.Errorf("geodata: open %s: %w", path, err)
	}
	defer f.Close()
	return idx.LoadGeoNames(f)
}

// LoadGeoNames parses tab-separated GeoNames city records from r, preserving
// built-in localized Chinese city names and ignoring raw numeric admin1 codes.
func (idx *Index) LoadGeoNames(r io.Reader) (int, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	n := 0
	for sc.Scan() {
		line := sc.Text()
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		cols := strings.Split(line, "\t")
		if len(cols) < 11 {
			continue
		}
		lat, err1 := strconv.ParseFloat(cols[4], 64)
		lon, err2 := strconv.ParseFloat(cols[5], 64)
		if err1 != nil || err2 != nil || !ValidCoords(lat, lon) {
			continue
		}
		cc := strings.ToUpper(strings.TrimSpace(cols[8]))
		country, countryZH := countryName(cc)
		// GeoNames column 11 is an admin1 code (often numeric like "40" or "22").
		// Resolve via loaded admin1CodesASCII when available; never expose raw numeric codes.
		rawAdmin1 := strings.TrimSpace(cols[10])
		state := rawAdmin1
		if rawAdmin1 != "" && idx.admin1 != nil {
			if resolved, ok := idx.admin1[cc+"."+strings.ToUpper(rawAdmin1)]; ok {
				state = resolved
			}
		}
		if isNumericCode(state) {
			state = ""
		}
		p := Place{
			City:        strings.TrimSpace(cols[1]),
			State:       state,
			Country:     country,
			CountryZH:   countryZH,
			CountryCode: cc,
			Lat:         lat,
			Lon:         lon,
		}
		// Merge with any existing built-in city within 15 km so localized
		// Chinese names and states are preserved rather than shadowed.
		if merged := idx.mergeNearby(p); merged {
			n++
			continue
		}
		idx.add(p)
		n++
	}
	if err := sc.Err(); err != nil {
		return n, fmt.Errorf("geodata: read geonames: %w", err)
	}
	return n, nil
}

func isNumericCode(s string) bool {
	if s == "" {
		return false
	}
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func (idx *Index) mergeNearby(incoming Place) bool {
	center := binOf(incoming.Lat, incoming.Lon)
	for dLat := -1; dLat <= 1; dLat++ {
		for dLon := -1; dLon <= 1; dLon++ {
			k := cellKey{latBin: center.latBin + dLat, lonBin: wrapLonBin(center.lonBin + dLon)}
			list := idx.cells[k]
			for i := range list {
				existing := &list[i]
				if strings.EqualFold(existing.CountryCode, incoming.CountryCode) &&
					HaversineKm(existing.Lat, existing.Lon, incoming.Lat, incoming.Lon) <= 15.0 &&
					(strings.EqualFold(existing.City, incoming.City) || existing.CityZH != "") {
					if existing.State == "" && incoming.State != "" {
						existing.State = incoming.State
					}
					return true
				}
			}
		}
	}
	return false
}

func (idx *Index) add(p Place) {
	k := binOf(p.Lat, p.Lon)
	idx.cells[k] = append(idx.cells[k], p)
}

func binOf(lat, lon float64) cellKey {
	return cellKey{
		latBin: int(math.Floor(lat / 2.0)),
		lonBin: wrapLonBin(int(math.Floor(lon / 2.0))),
	}
}

// wrapLonBin wraps 2-degree longitude bins cleanly into [-90, 89] across the
// ±180° antimeridian.
func wrapLonBin(b int) int {
	const totalBins = 180 // 360 / 2
	b = ((b+90)%totalBins + totalBins) % totalBins
	return b - 90
}

// Lookup returns the nearest known Place within maxKm of (lat, lon), expanding
// the longitude search span at high latitudes and wrapping across ±180°.
func (idx *Index) Lookup(lat, lon float64) (Place, bool) {
	if !ValidCoords(lat, lon) {
		return Place{}, false
	}
	center := binOf(lat, lon)
	latSteps := max(1, int(math.Ceil(idx.maxKm/222.0)))
	cosLat := math.Cos(lat * math.Pi / 180.0)
	if cosLat < 0.05 {
		cosLat = 0.05
	}
	lonSteps := min(90, max(1, int(math.Ceil(idx.maxKm/(222.0*cosLat)))))

	var best Place
	bestDist := math.MaxFloat64
	found := false

	for dLat := -latSteps; dLat <= latSteps; dLat++ {
		for dLon := -lonSteps; dLon <= lonSteps; dLon++ {
			k := cellKey{latBin: center.latBin + dLat, lonBin: wrapLonBin(center.lonBin + dLon)}
			for _, p := range idx.cells[k] {
				d := HaversineKm(lat, lon, p.Lat, p.Lon)
				if d < bestDist {
					bestDist = d
					best = p
					found = true
				}
			}
		}
	}
	if !found || bestDist > idx.maxKm {
		// Remote wilderness / desert / mountain fallback via coarse country polygons.
		if fallback, ok := lookupCountryFallback(lat, lon); ok {
			return fallback, true
		}
		return Place{}, false
	}
	best.DistanceKm = bestDist
	return best, true
}

// ReverseGeocode resolves (lat, lon) into localized (city, state, country).
func (idx *Index) ReverseGeocode(lat, lon float64, lang string) (city, state, country string, ok bool) {
	p, found := idx.Lookup(lat, lon)
	if !found {
		return "", "", "", false
	}
	city, state, country = p.Localized(lang)
	return city, state, country, true
}

func countryName(code string) (en, zh string) {
	if c, ok := countryNames[strings.ToUpper(code)]; ok {
		return c[0], c[1]
	}
	return code, code
}

var countryNames = map[string][2]string{
	"CN": {"China", "中国"},
	"HK": {"Hong Kong", "中国香港"},
	"MO": {"Macau", "中国澳门"},
	"TW": {"Taiwan", "中国台湾"},
	"JP": {"Japan", "日本"},
	"KR": {"South Korea", "韩国"},
	"SG": {"Singapore", "新加坡"},
	"TH": {"Thailand", "泰国"},
	"MY": {"Malaysia", "马来西亚"},
	"VN": {"Vietnam", "越南"},
	"ID": {"Indonesia", "印度尼西亚"},
	"PH": {"Philippines", "菲律宾"},
	"US": {"United States", "美国"},
	"CA": {"Canada", "加拿大"},
	"GB": {"United Kingdom", "英国"},
	"FR": {"France", "法国"},
	"DE": {"Germany", "德国"},
	"IT": {"Italy", "意大利"},
	"ES": {"Spain", "西班牙"},
	"CH": {"Switzerland", "瑞士"},
	"NL": {"Netherlands", "荷兰"},
	"AU": {"Australia", "澳大利亚"},
	"NZ": {"New Zealand", "新西兰"},
	"AE": {"United Arab Emirates", "阿联酋"},
	"TR": {"Turkey", "土耳其"},
	"RU": {"Russia", "俄罗斯"},
	"IN": {"India", "印度"},
	"BR": {"Brazil", "巴西"},
	"MX": {"Mexico", "墨西哥"},
	"IS": {"Iceland", "冰岛"},
	"NO": {"Norway", "挪威"},
}

// builtinCities covers major Greater China cities, popular Asian travel hubs
// and major global metropolitan areas out of the box with zero external files.
var builtinCities = []Place{
	// Greater China
	{City: "Beijing", CityZH: "北京", State: "Beijing", StateZH: "北京市", Country: "China", CountryZH: "中国", CountryCode: "CN", Lat: 39.9042, Lon: 116.4074},
	{City: "Shanghai", CityZH: "上海", State: "Shanghai", StateZH: "上海市", Country: "China", CountryZH: "中国", CountryCode: "CN", Lat: 31.2304, Lon: 121.4737},
	{City: "Guangzhou", CityZH: "广州", State: "Guangdong", StateZH: "广东省", Country: "China", CountryZH: "中国", CountryCode: "CN", Lat: 23.1291, Lon: 113.2644},
	{City: "Shenzhen", CityZH: "深圳", State: "Guangdong", StateZH: "广东省", Country: "China", CountryZH: "中国", CountryCode: "CN", Lat: 22.5431, Lon: 114.0579},
	{City: "Hangzhou", CityZH: "杭州", State: "Zhejiang", StateZH: "浙江省", Country: "China", CountryZH: "中国", CountryCode: "CN", Lat: 30.2741, Lon: 120.1551},
	{City: "Chengdu", CityZH: "成都", State: "Sichuan", StateZH: "四川省", Country: "China", CountryZH: "中国", CountryCode: "CN", Lat: 30.5728, Lon: 104.0668},
	{City: "Chongqing", CityZH: "重庆", State: "Chongqing", StateZH: "重庆市", Country: "China", CountryZH: "中国", CountryCode: "CN", Lat: 29.4316, Lon: 106.9123},
	{City: "Nanjing", CityZH: "南京", State: "Jiangsu", StateZH: "江苏省", Country: "China", CountryZH: "中国", CountryCode: "CN", Lat: 32.0603, Lon: 118.7969},
	{City: "Suzhou", CityZH: "苏州", State: "Jiangsu", StateZH: "江苏省", Country: "China", CountryZH: "中国", CountryCode: "CN", Lat: 31.2989, Lon: 120.5853},
	{City: "Wuhan", CityZH: "武汉", State: "Hubei", StateZH: "湖北省", Country: "China", CountryZH: "中国", CountryCode: "CN", Lat: 30.5928, Lon: 114.3055},
	{City: "Xi'an", CityZH: "西安", State: "Shaanxi", StateZH: "陕西省", Country: "China", CountryZH: "中国", CountryCode: "CN", Lat: 34.3416, Lon: 108.9398},
	{City: "Tianjin", CityZH: "天津", State: "Tianjin", StateZH: "天津市", Country: "China", CountryZH: "中国", CountryCode: "CN", Lat: 39.3434, Lon: 117.3616},
	{City: "Changsha", CityZH: "长沙", State: "Hunan", StateZH: "湖南省", Country: "China", CountryZH: "中国", CountryCode: "CN", Lat: 28.2282, Lon: 112.9388},
	{City: "Qingdao", CityZH: "青岛", State: "Shandong", StateZH: "山东省", Country: "China", CountryZH: "中国", CountryCode: "CN", Lat: 36.0671, Lon: 120.3826},
	{City: "Xiamen", CityZH: "厦门", State: "Fujian", StateZH: "福建省", Country: "China", CountryZH: "中国", CountryCode: "CN", Lat: 24.4798, Lon: 118.0894},
	{City: "Fuzhou", CityZH: "福州", State: "Fujian", StateZH: "福建省", Country: "China", CountryZH: "中国", CountryCode: "CN", Lat: 26.0745, Lon: 119.2965},
	{City: "Sanya", CityZH: "三亚", State: "Hainan", StateZH: "海南省", Country: "China", CountryZH: "中国", CountryCode: "CN", Lat: 18.2528, Lon: 109.5120},
	{City: "Haikou", CityZH: "海口", State: "Hainan", StateZH: "海南省", Country: "China", CountryZH: "中国", CountryCode: "CN", Lat: 20.0440, Lon: 110.1999},
	{City: "Kunming", CityZH: "昆明", State: "Yunnan", StateZH: "云南省", Country: "China", CountryZH: "中国", CountryCode: "CN", Lat: 24.8801, Lon: 102.8329},
	{City: "Lijiang", CityZH: "丽江", State: "Yunnan", StateZH: "云南省", Country: "China", CountryZH: "中国", CountryCode: "CN", Lat: 26.8721, Lon: 100.2299},
	{City: "Dali", CityZH: "大理", State: "Yunnan", StateZH: "云南省", Country: "China", CountryZH: "中国", CountryCode: "CN", Lat: 25.6065, Lon: 100.2676},
	{City: "Guilin", CityZH: "桂林", State: "Guangxi", StateZH: "广西壮族自治区", Country: "China", CountryZH: "中国", CountryCode: "CN", Lat: 25.2736, Lon: 110.2900},
	{City: "Harbin", CityZH: "哈尔滨", State: "Heilongjiang", StateZH: "黑龙江省", Country: "China", CountryZH: "中国", CountryCode: "CN", Lat: 45.8038, Lon: 126.5350},
	{City: "Dalian", CityZH: "大连", State: "Liaoning", StateZH: "辽宁省", Country: "China", CountryZH: "中国", CountryCode: "CN", Lat: 38.9140, Lon: 121.6147},
	{City: "Shenyang", CityZH: "沈阳", State: "Liaoning", StateZH: "辽宁省", Country: "China", CountryZH: "中国", CountryCode: "CN", Lat: 41.8057, Lon: 123.4315},
	{City: "Zhengzhou", CityZH: "郑州", State: "Henan", StateZH: "河南省", Country: "China", CountryZH: "中国", CountryCode: "CN", Lat: 34.7466, Lon: 113.6253},
	{City: "Jinan", CityZH: "济南", State: "Shandong", StateZH: "山东省", Country: "China", CountryZH: "中国", CountryCode: "CN", Lat: 36.6512, Lon: 117.1201},
	{City: "Hefei", CityZH: "合肥", State: "Anhui", StateZH: "安徽省", Country: "China", CountryZH: "中国", CountryCode: "CN", Lat: 31.8206, Lon: 117.2272},
	{City: "Ningbo", CityZH: "宁波", State: "Zhejiang", StateZH: "浙江省", Country: "China", CountryZH: "中国", CountryCode: "CN", Lat: 29.8683, Lon: 121.5440},
	{City: "Zhuhai", CityZH: "珠海", State: "Guangdong", StateZH: "广东省", Country: "China", CountryZH: "中国", CountryCode: "CN", Lat: 22.2710, Lon: 113.5767},
	{City: "Lhasa", CityZH: "拉萨", State: "Tibet", StateZH: "西藏自治区", Country: "China", CountryZH: "中国", CountryCode: "CN", Lat: 29.6500, Lon: 91.1000},
	{City: "Urumqi", CityZH: "乌鲁木齐", State: "Xinjiang", StateZH: "新疆维吾尔自治区", Country: "China", CountryZH: "中国", CountryCode: "CN", Lat: 43.8256, Lon: 87.6168},
	{City: "Hong Kong", CityZH: "香港", State: "Hong Kong", StateZH: "香港", Country: "Hong Kong", CountryZH: "中国香港", CountryCode: "HK", Lat: 22.3193, Lon: 114.1694},
	{City: "Macau", CityZH: "澳门", State: "Macau", StateZH: "澳门", Country: "Macau", CountryZH: "中国澳门", CountryCode: "MO", Lat: 22.1987, Lon: 113.5439},
	{City: "Taipei", CityZH: "台北", State: "Taipei", StateZH: "台北市", Country: "Taiwan", CountryZH: "中国台湾", CountryCode: "TW", Lat: 25.0330, Lon: 121.5654},
	{City: "Kaohsiung", CityZH: "高雄", State: "Kaohsiung", StateZH: "高雄市", Country: "Taiwan", CountryZH: "中国台湾", CountryCode: "TW", Lat: 22.6273, Lon: 120.3014},

	// East & Southeast Asia
	{City: "Tokyo", CityZH: "东京", State: "Tokyo", StateZH: "东京都", Country: "Japan", CountryZH: "日本", CountryCode: "JP", Lat: 35.6762, Lon: 139.6503},
	{City: "Osaka", CityZH: "大阪", State: "Osaka", StateZH: "大阪府", Country: "Japan", CountryZH: "日本", CountryCode: "JP", Lat: 34.6937, Lon: 135.5023},
	{City: "Kyoto", CityZH: "京都", State: "Kyoto", StateZH: "京都府", Country: "Japan", CountryZH: "日本", CountryCode: "JP", Lat: 35.0116, Lon: 135.7681},
	{City: "Sapporo", CityZH: "札幌", State: "Hokkaido", StateZH: "北海道", Country: "Japan", CountryZH: "日本", CountryCode: "JP", Lat: 43.0618, Lon: 141.3545},
	{City: "Fukuoka", CityZH: "福冈", State: "Fukuoka", StateZH: "福冈县", Country: "Japan", CountryZH: "日本", CountryCode: "JP", Lat: 33.5902, Lon: 130.4017},
	{City: "Naha", CityZH: "那霸", State: "Okinawa", StateZH: "冲绳县", Country: "Japan", CountryZH: "日本", CountryCode: "JP", Lat: 26.2124, Lon: 127.6809},
	{City: "Seoul", CityZH: "首尔", State: "Seoul", StateZH: "首尔", Country: "South Korea", CountryZH: "韩国", CountryCode: "KR", Lat: 37.5665, Lon: 126.9780},
	{City: "Busan", CityZH: "釜山", State: "Busan", StateZH: "釜山", Country: "South Korea", CountryZH: "韩国", CountryCode: "KR", Lat: 35.1796, Lon: 129.0756},
	{City: "Jeju", CityZH: "济州", State: "Jeju", StateZH: "济州道", Country: "South Korea", CountryZH: "韩国", CountryCode: "KR", Lat: 33.4996, Lon: 126.5312},
	{City: "Singapore", CityZH: "新加坡", State: "Singapore", StateZH: "新加坡", Country: "Singapore", CountryZH: "新加坡", CountryCode: "SG", Lat: 1.3521, Lon: 103.8198},
	{City: "Bangkok", CityZH: "曼谷", State: "Bangkok", StateZH: "曼谷", Country: "Thailand", CountryZH: "泰国", CountryCode: "TH", Lat: 13.7563, Lon: 100.5018},
	{City: "Chiang Mai", CityZH: "清迈", State: "Chiang Mai", StateZH: "清迈府", Country: "Thailand", CountryZH: "泰国", CountryCode: "TH", Lat: 18.7883, Lon: 98.9853},
	{City: "Phuket", CityZH: "普吉", State: "Phuket", StateZH: "普吉府", Country: "Thailand", CountryZH: "泰国", CountryCode: "TH", Lat: 7.8804, Lon: 98.3923},
	{City: "Kuala Lumpur", CityZH: "吉隆坡", State: "Kuala Lumpur", StateZH: "吉隆坡", Country: "Malaysia", CountryZH: "马来西亚", CountryCode: "MY", Lat: 3.1390, Lon: 101.6869},
	{City: "Denpasar", CityZH: "巴厘岛", State: "Bali", StateZH: "巴厘省", Country: "Indonesia", CountryZH: "印度尼西亚", CountryCode: "ID", Lat: -8.6705, Lon: 115.2126},
	{City: "Ho Chi Minh City", CityZH: "胡志明市", State: "Ho Chi Minh", StateZH: "胡志明市", Country: "Vietnam", CountryZH: "越南", CountryCode: "VN", Lat: 10.8231, Lon: 106.6297},
	{City: "Hanoi", CityZH: "河内", State: "Hanoi", StateZH: "河内", Country: "Vietnam", CountryZH: "越南", CountryCode: "VN", Lat: 21.0285, Lon: 105.8542},

	// North America, Europe & Oceania
	{City: "New York", CityZH: "纽约", State: "New York", StateZH: "纽约州", Country: "United States", CountryZH: "美国", CountryCode: "US", Lat: 40.7128, Lon: -74.0060},
	{City: "San Francisco", CityZH: "旧金山", State: "California", StateZH: "加利福尼亚州", Country: "United States", CountryZH: "美国", CountryCode: "US", Lat: 37.7749, Lon: -122.4194},
	{City: "Los Angeles", CityZH: "洛杉矶", State: "California", StateZH: "加利福尼亚州", Country: "United States", CountryZH: "美国", CountryCode: "US", Lat: 34.0522, Lon: -118.2437},
	{City: "Seattle", CityZH: "西雅图", State: "Washington", StateZH: "华盛顿州", Country: "United States", CountryZH: "美国", CountryCode: "US", Lat: 47.6062, Lon: -122.3321},
	{City: "Chicago", CityZH: "芝加哥", State: "Illinois", StateZH: "伊利诺伊州", Country: "United States", CountryZH: "美国", CountryCode: "US", Lat: 41.8781, Lon: -87.6298},
	{City: "Boston", CityZH: "波士顿", State: "Massachusetts", StateZH: "马萨诸塞州", Country: "United States", CountryZH: "美国", CountryCode: "US", Lat: 42.3601, Lon: -71.0589},
	{City: "Honolulu", CityZH: "檀香山", State: "Hawaii", StateZH: "夏威夷州", Country: "United States", CountryZH: "美国", CountryCode: "US", Lat: 21.3069, Lon: -157.8583},
	{City: "Vancouver", CityZH: "温哥华", State: "British Columbia", StateZH: "不列颠哥伦比亚省", Country: "Canada", CountryZH: "加拿大", CountryCode: "CA", Lat: 49.2827, Lon: -123.1207},
	{City: "Toronto", CityZH: "多伦多", State: "Ontario", StateZH: "安大略省", Country: "Canada", CountryZH: "加拿大", CountryCode: "CA", Lat: 43.6532, Lon: -79.3832},
	{City: "London", CityZH: "伦敦", State: "England", StateZH: "英格兰", Country: "United Kingdom", CountryZH: "英国", CountryCode: "GB", Lat: 51.5074, Lon: -0.1278},
	{City: "Paris", CityZH: "巴黎", State: "Ile-de-France", StateZH: "法兰西岛", Country: "France", CountryZH: "法国", CountryCode: "FR", Lat: 48.8566, Lon: 2.3522},
	{City: "Berlin", CityZH: "柏林", State: "Berlin", StateZH: "柏林", Country: "Germany", CountryZH: "德国", CountryCode: "DE", Lat: 52.5200, Lon: 13.4050},
	{City: "Munich", CityZH: "慕尼黑", State: "Bavaria", StateZH: "巴伐利亚", Country: "Germany", CountryZH: "德国", CountryCode: "DE", Lat: 48.1351, Lon: 11.5820},
	{City: "Rome", CityZH: "罗马", State: "Lazio", StateZH: "拉齐奥", Country: "Italy", CountryZH: "意大利", CountryCode: "IT", Lat: 41.9028, Lon: 12.4964},
	{City: "Milan", CityZH: "米兰", State: "Lombardy", StateZH: "伦巴第", Country: "Italy", CountryZH: "意大利", CountryCode: "IT", Lat: 45.4642, Lon: 9.1900},
	{City: "Venice", CityZH: "威尼斯", State: "Veneto", StateZH: "威尼托", Country: "Italy", CountryZH: "意大利", CountryCode: "IT", Lat: 45.4408, Lon: 12.3155},
	{City: "Barcelona", CityZH: "巴塞罗那", State: "Catalonia", StateZH: "加泰罗尼亚", Country: "Spain", CountryZH: "西班牙", CountryCode: "ES", Lat: 41.3874, Lon: 2.1686},
	{City: "Madrid", CityZH: "马德里", State: "Madrid", StateZH: "马德里", Country: "Spain", CountryZH: "西班牙", CountryCode: "ES", Lat: 40.4168, Lon: -3.7038},
	{City: "Zurich", CityZH: "苏黎世", State: "Zurich", StateZH: "苏黎世州", Country: "Switzerland", CountryZH: "瑞士", CountryCode: "CH", Lat: 47.3769, Lon: 8.5417},
	{City: "Amsterdam", CityZH: "阿姆斯特丹", State: "North Holland", StateZH: "北荷兰省", Country: "Netherlands", CountryZH: "荷兰", CountryCode: "NL", Lat: 52.3676, Lon: 4.9041},
	{City: "Sydney", CityZH: "悉尼", State: "New South Wales", StateZH: "新南威尔士州", Country: "Australia", CountryZH: "澳大利亚", CountryCode: "AU", Lat: -33.8688, Lon: 151.2093},
	{City: "Melbourne", CityZH: "墨尔本", State: "Victoria", StateZH: "维多利亚州", Country: "Australia", CountryZH: "澳大利亚", CountryCode: "AU", Lat: -37.8136, Lon: 144.9631},
	{City: "Auckland", CityZH: "奥克兰", State: "Auckland", StateZH: "奥克兰", Country: "New Zealand", CountryZH: "新西兰", CountryCode: "NZ", Lat: -36.8485, Lon: 174.7633},
	{City: "Queenstown", CityZH: "皇后镇", State: "Otago", StateZH: "奥塔哥", Country: "New Zealand", CountryZH: "新西兰", CountryCode: "NZ", Lat: -45.0312, Lon: 168.6626},
	{City: "Dubai", CityZH: "迪拜", State: "Dubai", StateZH: "迪拜", Country: "United Arab Emirates", CountryZH: "阿联酋", CountryCode: "AE", Lat: 25.2048, Lon: 55.2708},
	{City: "Istanbul", CityZH: "伊斯坦布尔", State: "Istanbul", StateZH: "伊斯坦布尔", Country: "Turkey", CountryZH: "土耳其", CountryCode: "TR", Lat: 41.0082, Lon: 28.9784},
}
