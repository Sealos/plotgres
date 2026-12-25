// Package charts has what the web app and the server share to draw charts.
package charts

import _ "embed" // for the files below

// Countries are the shapes of the countries, as scripts/map-countries.ts writes them.
//
//go:embed countries.json
var Countries []byte

// CountryNames are the names of the same countries in several languages, as scripts/country-names.ts writes them.
//
//go:embed countryNames.json
var CountryNames []byte
