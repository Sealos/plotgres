// Makes web/src/charts/countryNames.json, the names by which the server finds the countries of a map of regions:
//
//   node scripts/country-names.ts
//
// The web app has most of them from the browser, and Go has no such list. The file has a text for each country of countries.json, in
// their order: all names that find it there, besides its codes. Run it again after a change of countries.json or countries.ts.
// A test of the web app looks every name up.
import { writeFileSync } from "node:fs";
import { registerHooks } from "node:module";

// The web app imports its files without their ending, and JSON without saying so.
registerHooks({
  resolve: (name, context, next) => (name.endsWith(".json") ? { ...next(name, { ...context, importAttributes: { type: "json" } }), importAttributes: { type: "json" } } : next(/^\.\.?\//.test(name) && !/\.\w+$/.test(name) ? `${name}.ts` : name, context)),
});
const charts = `${import.meta.dirname}/../web/src/charts`;
const { allCountries } = (await import(`${charts}/countries.ts`)) as typeof import("../web/src/charts/countries.ts");
const { all, names } = allCountries();
const written = all.map((country) => [...names].filter(([, found]) => found === country).map(([name]) => name).sort().join("|"));
writeFileSync(`${charts}/countryNames.json`, `${JSON.stringify(written)}\n`);
