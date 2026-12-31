package geodata_test

import (
	"strings"
	"testing"

	"github.com/mavioai/mavio/libs/geodata"
)

func TestEncodeGeohashAndHaversine(t *testing.T) {
	gh := geodata.EncodeGeohash(35.6762, 139.6503, 6)
	if len(gh) != 6 || !strings.HasPrefix(gh, "xn76") {
		t.Fatalf("Tokyo geohash = %q, want prefix xn76", gh)
	}
	// Beijing to Shanghai is ~1068 km.
	d := geodata.HaversineKm(39.9042, 116.4074, 31.2304, 121.4737)
	if d < 1050 || d > 1090 {
		t.Fatalf("Beijing-Shanghai distance = %.1f km, want ~1068 km", d)
	}
	if geodata.ValidCoords(0, 0) {
		t.Errorf("Null Island (0, 0) should be rejected")
	}
	if geodata.ValidCoords(91, 0) {
		t.Errorf("lat > 90 should be rejected")
	}
}

func TestOfflineLookupAndGeoNamesLoad(t *testing.T) {
	idx := geodata.NewDefault()
	// Shibuya, Tokyo
	p, ok := idx.Lookup(35.6580, 139.7016)
	if !ok {
		t.Fatalf("expected match near Tokyo")
	}
	if p.City != "Tokyo" || p.CityZH != "东京" || p.CountryZH != "日本" {
		t.Fatalf("got = %+v, want Tokyo / 东京 / 日本", p)
	}
	city, _, country := p.Localized("zh-Hans")
	if city != "东京" || country != "日本" {
		t.Fatalf("Localized(zh-Hans) = (%q, %q)", city, country)
	}

	// Middle of the Pacific Ocean should not match any city.
	if _, ok := idx.Lookup(0.0, -150.0); ok {
		t.Fatalf("expected no match in middle of Pacific")
	}

	// Loading custom GeoNames TSV records works.
	tsv := "12345\tHakodate\tHakodate\t\t41.7687\t140.7288\tP\tPPLA\tJP\t\tHokkaido\t\t\t\t250000\n"
	n, err := idx.LoadGeoNames(strings.NewReader(tsv))
	if err != nil || n != 1 {
		t.Fatalf("LoadGeoNames = (%d, %v), want (1, nil)", n, err)
	}
	p2, ok := idx.Lookup(41.77, 140.73)
	if !ok || p2.City != "Hakodate" {
		t.Fatalf("Lookup(Hakodate) = (%+v, %v)", p2, ok)
	}

	// Loading an English GeoNames record near built-in Tokyo with numeric admin1 "40"
	// must NOT overwrite Tokyo's Chinese name or inject "40" as State.
	tsvTokyo := "1850147\tTokyo\tTokyo\t\t35.6895\t139.6917\tP\tPPLC\tJP\t\t40\t\t\t\t9733276\n"
	if _, err := idx.LoadGeoNames(strings.NewReader(tsvTokyo)); err != nil {
		t.Fatalf("LoadGeoNames(Tokyo): %v", err)
	}
	pTokyo, ok := idx.Lookup(35.6895, 139.6917)
	if !ok || pTokyo.CityZH != "东京" || pTokyo.State == "40" {
		t.Fatalf("Tokyo after GeoNames merge = %+v, want CityZH=东京 and non-numeric State", pTokyo)
	}
}

func TestHighLatitudeAndAntimeridianLookup(t *testing.T) {
	idx := geodata.NewDefault()
	// Add a high-latitude Arctic city (~70°N where 1° lon ≈ 38 km, so 150 km spans >2 grid cells)
	// and a Pacific town right beside the ±180° antimeridian.
	tsv := strings.Join([]string{
		"1\tTromso\tTromso\t\t69.6492\t18.9553\tP\tPPLA\tNO\t\tTroms\t\t\t\t75000",
		"2\tTaveuni\tTaveuni\t\t-16.8500\t179.9500\tP\tPPL\tFJ\t\tNorthern\t\t\t\t15000",
	}, "\n") + "\n"
	if n, err := idx.LoadGeoNames(strings.NewReader(tsv)); err != nil || n != 2 {
		t.Fatalf("LoadGeoNames = (%d, %v), want (2, nil)", n, err)
	}
	// ~115 km east of Tromso (~3° longitude difference at 69.6°N).
	pArctic, ok := idx.Lookup(69.65, 21.95)
	if !ok || pArctic.City != "Tromso" {
		t.Fatalf("high-latitude Lookup = (%+v, %v), want Tromso", pArctic, ok)
	}
	// Just across the antimeridian at -179.85° (~21 km east of +179.95°).
	pDateLine, ok := idx.Lookup(-16.85, -179.85)
	if !ok || pDateLine.City != "Taveuni" {
		t.Fatalf("antimeridian Lookup = (%+v, %v), want Taveuni", pDateLine, ok)
	}
}

func TestAdmin1ResolutionAndCountryPolygonFallback(t *testing.T) {
	idx := geodata.NewDefault()
	// Load admin1 mapping before GeoNames cities.
	admin1 := "JP.12\tHokkaido\tHokkaido\t2130037\nUS.MT\tMontana\tMontana\t5667009\n"
	if n, err := idx.LoadAdmin1(strings.NewReader(admin1)); err != nil || n != 2 {
		t.Fatalf("LoadAdmin1 = (%d, %v), want (2, nil)", n, err)
	}
	cityTSV := "99999\tBozeman\tBozeman\t\t45.6770\t-111.0429\tP\tPPLA2\tUS\t\tMT\t\t\t\t53000\n"
	if _, err := idx.LoadGeoNames(strings.NewReader(cityTSV)); err != nil {
		t.Fatalf("LoadGeoNames: %v", err)
	}
	p, ok := idx.Lookup(45.68, -111.04)
	if !ok || p.City != "Bozeman" || p.State != "Montana" {
		t.Fatalf("Lookup(Bozeman) = (%+v, %v), want State=Montana", p, ok)
	}

	// Remote wilderness >150 km from any built-in city: Tibetan Plateau / Taklamakan (38.5N, 83.0E)
	// should fall back to China via Natural Earth coarse polygon!
	city, _, country, ok := idx.ReverseGeocode(38.5, 83.0, "zh-Hans")
	if !ok || city != "" || country != "中国" {
		t.Fatalf("ReverseGeocode(Taklamakan) = (%q, %q, %v), want (\"\", \"中国\", true)", city, country, ok)
	}
	// Remote Australian Outback (-25.34, 131.03 Uluru) -> Australia
	_, _, countryAU, ok := idx.ReverseGeocode(-25.3444, 131.0369, "en")
	if !ok || countryAU != "Australia" {
		t.Fatalf("ReverseGeocode(Uluru) = (%q, %v), want Australia", countryAU, ok)
	}
}
