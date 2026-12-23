package readable

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

var (
	placeKind   = regexp.MustCompile(`"type"\s*:\s*"(Point|MultiPoint|LineString|MultiLineString|Polygon|MultiPolygon|GeometryCollection)"`)
	placeBinary = regexp.MustCompile(`^[0-9A-Fa-f]{10,64}`)
	placeEmpty  = regexp.MustCompile(`"coordinates"\s*:\s*\[\s*\]`)
	position    = regexp.MustCompile(`(?i)"coordinates"\s*:\s*\[\s*(-?[\d.]+(?:e[-+]?\d+)?)\s*,\s*(-?[\d.]+(?:e[-+]?\d+)?)`)
	pointsHad   = regexp.MustCompile(`^\{"points":(\d+),`)
	pointEnd    = regexp.MustCompile(`\d\s*\]`)
	shapeWords  = map[string]string{"LineString": "Line", "MultiLineString": "Line", "Polygon": "Area", "MultiPolygon": "Area"}
)

// Place returns a place in words. The value is GeoJSON, or what PostGIS writes itself. It returns false for anything
// else. web/src/results/places.ts has the same rules, and placeCases.json beside it has examples for both.
func Place(value string) (string, bool) {
	if start := placeBinary.FindString(value); start != "" && len(start) == min(len(value), 64) {
		// One byte for the order of the others, then four for the kind, whose highest ones have the flags.
		flags := start[2:4]
		if strings.HasPrefix(start, "01") {
			flags = start[8:10]
		}
		if bits, _ := strconv.ParseUint(flags, 16, 8); bits&0x20 == 0 {
			return "Place without a reference system", true
		}
		return "Place that was not converted", true
	}
	kind := placeKind.FindStringSubmatch(value)
	switch {
	case !strings.HasPrefix(value, "{") || kind == nil:
		return "", false
	case kind[1] == "GeometryCollection":
		return "Several shapes", true
	case placeEmpty.MatchString(value):
		return "Empty place", true
	case kind[1] == "Point":
		found := position.FindStringSubmatch(value)
		if found == nil {
			return "Point", true
		}
		return degrees(found[2], "N", "S") + ", " + degrees(found[1], "E", "W"), true
	}
	count := 0
	if had := pointsHad.FindStringSubmatch(value); had != nil {
		count, _ = strconv.Atoi(had[1])
	} else {
		count = len(pointEnd.FindAllStringIndex(value, -1))
	}
	points := grouped(count) + " points"
	if count == 1 {
		points = "1 point"
	}
	if word := shapeWords[kind[1]]; word != "" {
		return word + " with " + points, true
	}
	return points, true
}

func degrees(text, positive, negative string) string {
	value, _ := strconv.ParseFloat(text, 64)
	rounded := math.Round(math.Abs(value)*1e5) / 1e5
	side := positive
	if value < 0 && rounded > 0 {
		side = negative
	}
	return strconv.FormatFloat(rounded, 'f', -1, 64) + "° " + side
}

// grouped writes a number with commas.
func grouped(n int) string {
	text := strconv.Itoa(n)
	for at := len(text) - 3; at > 0; at -= 3 {
		text = text[:at] + "," + text[at:]
	}
	return text
}
