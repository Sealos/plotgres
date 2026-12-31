# Changelog

## [0.10.0](https://github.com/Sealos/plotgres/compare/v0.9.1...v0.10.0) (2026-12-31)


### Added

* run Plotgres inside a Go application ([#340](https://github.com/Sealos/plotgres/issues/340)) ([2689645](https://github.com/Sealos/plotgres/commit/2689645d2ab4d9f5a50d701b53a7d25cdd1c2f08))

## [0.9.1](https://github.com/Sealos/plotgres/compare/v0.9.0...v0.9.1) (2026-12-30)


### Fixed

* make "What changed?" readable on a phone ([#335](https://github.com/Sealos/plotgres/issues/335)) ([268e701](https://github.com/Sealos/plotgres/commit/268e70166500f6f08a59f412959da15fb8d798dc))
* tell a new webhook what a deleted one was told ([#334](https://github.com/Sealos/plotgres/issues/334)) ([95f03fe](https://github.com/Sealos/plotgres/commit/95f03fedfa32a1bd07c31b0c89808b90500f398b))

## [0.9.0](https://github.com/Sealos/plotgres/compare/v0.8.0...v0.9.0) (2026-12-30)


### Added

* show parts of parts as the rings of a sunburst ([#327](https://github.com/Sealos/plotgres/issues/327)) ([47d5f02](https://github.com/Sealos/plotgres/commit/47d5f02c5dc76dd345392e2afe1d41baaa84170b))
* show what a total is made of with a treemap ([#317](https://github.com/Sealos/plotgres/issues/317)) ([467a797](https://github.com/Sealos/plotgres/commit/467a79749f5316f8a6c4d73e39e57c89ed585796))
* show with a Sankey diagram how much goes from where to where ([#326](https://github.com/Sealos/plotgres/issues/326)) ([96601ea](https://github.com/Sealos/plotgres/commit/96601ea0965d8ac6010770252585139e32aae452))
* show with a waterfall how changes add up to a total ([#301](https://github.com/Sealos/plotgres/issues/301)) ([f908a71](https://github.com/Sealos/plotgres/commit/f908a71ed0ae989c9e4546d46a6ba97f02f648dd))


### Fixed

* hold and end the messages to a single recipient ([#304](https://github.com/Sealos/plotgres/issues/304)) ([f66b3ba](https://github.com/Sealos/plotgres/commit/f66b3bafa3236f8802dc332222ca390aa4b0afba))
* keep a check that a call had no time to save ([#314](https://github.com/Sealos/plotgres/issues/314)) ([6caf807](https://github.com/Sealos/plotgres/commit/6caf807bfb1f640510d3ca6bb85e568954716b71))

## [0.8.0](https://github.com/Sealos/plotgres/compare/v0.7.0...v0.8.0) (2026-12-30)


### ⚠ BREAKING CHANGES

* DATABASE_URL is now PLOTGRES_DATABASE_URL, also as the key of a Secret for the Helm chart and Terraform. The old name is not read any more.

### Added

* begin the name of every setting with PLOTGRES_ ([#250](https://github.com/Sealos/plotgres/issues/250)) ([3e3c554](https://github.com/Sealos/plotgres/commit/3e3c55480cfccf94e6f30c1ca473e174c23d7d00))
* publish the npm packages from GitHub, with a new guide for Node.js ([#296](https://github.com/Sealos/plotgres/issues/296)) ([750bba1](https://github.com/Sealos/plotgres/commit/750bba1a714a31d7d3518a50cc1f7c07c3e35b43))
* run below a path of a host ([#252](https://github.com/Sealos/plotgres/issues/252)) ([9f042b8](https://github.com/Sealos/plotgres/commit/9f042b8cd6bdde52af936607fedc4cafe99b7889))
* run inside a Node.js application ([#253](https://github.com/Sealos/plotgres/issues/253)) ([dac4e3d](https://github.com/Sealos/plotgres/commit/dac4e3d6232ce03fdb1439ffe7318e3c79d3270c))
* run the compiled program in the npm packages ([#285](https://github.com/Sealos/plotgres/issues/285)) ([8dc5402](https://github.com/Sealos/plotgres/commit/8dc54026ffc13f8f574dcdb0dfbf522757df0c5b))
* run what is due when an address is called ([#260](https://github.com/Sealos/plotgres/issues/260)) ([59908b4](https://github.com/Sealos/plotgres/commit/59908b43ae05dd50fe439a1e40cf3473e6c6c350))
* show with a histogram how often numbers occur ([#295](https://github.com/Sealos/plotgres/issues/295)) ([585d89e](https://github.com/Sealos/plotgres/commit/585d89e50946c6166adcf35cf70c67ab7ca949d7))
* support PostgreSQL 19 ([#297](https://github.com/Sealos/plotgres/issues/297)) ([0926d09](https://github.com/Sealos/plotgres/commit/0926d096ae6ee53c398b97b5d1c96925526b6d10))
* the website is at plotgres.com ([#261](https://github.com/Sealos/plotgres/issues/261)) ([09ff064](https://github.com/Sealos/plotgres/commit/09ff064c3b714146a9f23246d8557754936a7acf))
* warn when the database user of a connection can do more than read ([#292](https://github.com/Sealos/plotgres/issues/292)) ([f6b1bde](https://github.com/Sealos/plotgres/commit/f6b1bde82d311a64a6e7eca0ab3778fe76396a10))


### Fixed

* give the theme menu of the website room for its arrow ([#286](https://github.com/Sealos/plotgres/issues/286)) ([b270345](https://github.com/Sealos/plotgres/commit/b27034527af5f02e5f6a6e129b0a963acec2d069))
* say things in the app in plain English ([#298](https://github.com/Sealos/plotgres/issues/298)) ([98c8b8d](https://github.com/Sealos/plotgres/commit/98c8b8d9e2b49bf5cb0b39e6ef2ad79b9d1e3e62))
* tell people about an alert that a call could not check ([#307](https://github.com/Sealos/plotgres/issues/307)) ([3e97476](https://github.com/Sealos/plotgres/commit/3e974767d2b4ea8794564b1ffcac8f20ca7a1327))

## [0.7.0](https://github.com/Sealos/plotgres/compare/v0.6.1...v0.7.0) (2026-12-26)


### Added

* end the first steps when a teammate has seen a dashboard ([#232](https://github.com/Sealos/plotgres/issues/232)) ([b3e63fc](https://github.com/Sealos/plotgres/commit/b3e63fccab783db99d4d66e5da5957011f4d714a))
* lead on after each step, and fold what few people need ([#229](https://github.com/Sealos/plotgres/issues/229)) ([58dc7aa](https://github.com/Sealos/plotgres/commit/58dc7aad48138edab708ad5790aefb9df45da072))
* lead visitors of the demo to an insight in three steps ([#228](https://github.com/Sealos/plotgres/issues/228)) ([4c938c9](https://github.com/Sealos/plotgres/commit/4c938c9503599b66bfca6e6f0c9bcf2932732298))
* load less for the demo, and show what is coming ([#240](https://github.com/Sealos/plotgres/issues/240)) ([4aec52b](https://github.com/Sealos/plotgres/commit/4aec52b96825182bd024db3d1ea7f27ae7794da5))
* quicker dashboards for several people, and fixes in the interface ([#239](https://github.com/Sealos/plotgres/issues/239)) ([8e852cd](https://github.com/Sealos/plotgres/commit/8e852cd922b2cae5f903f352df0b23c64fcffb1d))
* say when a limit left out rows, and suggest no misleading charts ([#230](https://github.com/Sealos/plotgres/issues/230)) ([cf7b61e](https://github.com/Sealos/plotgres/commit/cf7b61eaf67ebd438c7efe37a42700f0414becad))
* show which cards a filter leaves out, and make dashboards clear on tablets ([#227](https://github.com/Sealos/plotgres/issues/227)) ([f9f02dc](https://github.com/Sealos/plotgres/commit/f9f02dcd01f5101fd3bac92f0174b847929542ea))
* usual terms in the app and guides, and a new start page ([#243](https://github.com/Sealos/plotgres/issues/243)) ([bc20657](https://github.com/Sealos/plotgres/commit/bc20657431c64f88d1c3dd4e03de16310b19f84d))


### Fixed

* keep a number and its warning in view on small cards ([#242](https://github.com/Sealos/plotgres/issues/242)) ([f60ca4a](https://github.com/Sealos/plotgres/commit/f60ca4ad8250bfe77ac87f0428bf8583587bda40))
* open the menu of a chart with a tap, and scroll the page from a chart ([#231](https://github.com/Sealos/plotgres/issues/231)) ([ebe24cc](https://github.com/Sealos/plotgres/commit/ebe24ccf6e848b3f38ad249b9405ac620395327e))
* say clearly what happened in messages, and use one word for each thing ([#234](https://github.com/Sealos/plotgres/issues/234)) ([58a695e](https://github.com/Sealos/plotgres/commit/58a695e42f447115437aa59eb11bd48667dbbc0c))
* say which month a key figure is from, and offer the latest ([#235](https://github.com/Sealos/plotgres/issues/235)) ([80c9b68](https://github.com/Sealos/plotgres/commit/80c9b68968adfc35bceea890da2056b2ecf620eb))


### Faster

* ask for the cards on the screen first ([#233](https://github.com/Sealos/plotgres/issues/233)) ([0f0cb7b](https://github.com/Sealos/plotgres/commit/0f0cb7b5ca793433c7efce6ee007f2e471f13b1e))
* show the first chart of a dashboard sooner ([#238](https://github.com/Sealos/plotgres/issues/238)) ([bb07f65](https://github.com/Sealos/plotgres/commit/bb07f65bd53091fd4399dfd08ad85359ad306bb0))

## [0.6.1](https://github.com/Sealos/plotgres/compare/v0.6.0...v0.6.1) (2026-12-25)


### Fixed

* say what visitors lose when files change a connection ([#223](https://github.com/Sealos/plotgres/issues/223)) ([74ab171](https://github.com/Sealos/plotgres/commit/74ab171f86f38ab8a5541ecdbe69eb48f5fbc4cf))

## [0.6.0](https://github.com/Sealos/plotgres/compare/v0.5.0...v0.6.0) (2026-12-25)


### Added

* add funnels, gauges, box plots and maps of regions ([#214](https://github.com/Sealos/plotgres/issues/214)) ([ab35791](https://github.com/Sealos/plotgres/commit/ab357910c107e1436ccae22e4110bb2971582e91))
* help with SQL from a language model ([#205](https://github.com/Sealos/plotgres/issues/205)) ([feb57e7](https://github.com/Sealos/plotgres/commit/feb57e74e985cfb314ac88bf66d6f6cef8d1c2c7))
* keep questions, dashboards and settings in files ([#206](https://github.com/Sealos/plotgres/issues/206)) ([e765b02](https://github.com/Sealos/plotgres/commit/e765b02e48d85f4006d56103c8e646ca12c67f9a))
* let administrators see Plotgres as somebody else ([#204](https://github.com/Sealos/plotgres/issues/204)) ([076a6f0](https://github.com/Sealos/plotgres/commit/076a6f0b999ca72d840fad04f7744459507fa556))
* let programs send events ([#203](https://github.com/Sealos/plotgres/issues/203)) ([43103c0](https://github.com/Sealos/plotgres/commit/43103c0645000361778aa1d6b09b84bdb6c41faa))
* print dashboards and save charts as pictures ([#207](https://github.com/Sealos/plotgres/issues/207)) ([36c952d](https://github.com/Sealos/plotgres/commit/36c952d57a94bf2941fe7d70041c9d5e24fe1aaf))
* put pictures of charts into reports by email ([#213](https://github.com/Sealos/plotgres/issues/213)) ([053a7a6](https://github.com/Sealos/plotgres/commit/053a7a6dde56dbf0c69996755459c698dc950956))


### Fixed

* correct rare cases of box plots ([#220](https://github.com/Sealos/plotgres/issues/220)) ([d0c2354](https://github.com/Sealos/plotgres/commit/d0c23543a1183665f4a8a6e43a350ecede86a6e2))

## [0.5.0](https://github.com/Sealos/plotgres/compare/v0.4.1...v0.5.0) (2026-12-25)


### Added

* go deeper into charts and tables with a click ([#189](https://github.com/Sealos/plotgres/issues/189)) ([b0753ae](https://github.com/Sealos/plotgres/commit/b0753ae9f633acc1acacd0fc7d5dd9952a65b742))
* let each person choose and make a colour theme ([#192](https://github.com/Sealos/plotgres/issues/192)) ([502c473](https://github.com/Sealos/plotgres/commit/502c47328b8f6865236fbed45f6ddab425aa21e1))
* say what changed between two periods ([#193](https://github.com/Sealos/plotgres/issues/193)) ([1b5cc58](https://github.com/Sealos/plotgres/commit/1b5cc584b23fe2dab7504fae4f925461b39411b8))
* show on charts what happened ([#194](https://github.com/Sealos/plotgres/issues/194)) ([929ceda](https://github.com/Sealos/plotgres/commit/929ceda2fd2d2e3c6a5477734dc5a5eabf1ead16))
* show the first steps, and make forms and lists easier ([#181](https://github.com/Sealos/plotgres/issues/181)) ([73410e4](https://github.com/Sealos/plotgres/commit/73410e440ca4c916591b634cf58b8dd49da1fdfb))
* show with cohorts who comes back ([#190](https://github.com/Sealos/plotgres/issues/190)) ([419e6e7](https://github.com/Sealos/plotgres/commit/419e6e707902ff8affa701234debf286db127f28))
* use a pasted list like a table ([#197](https://github.com/Sealos/plotgres/issues/197)) ([f41f7b1](https://github.com/Sealos/plotgres/commit/f41f7b16dde21bb8cab0c7a2768c398fd9aa6d9a))


### Fixed

* give the team no question without its list ([#198](https://github.com/Sealos/plotgres/issues/198)) ([0764875](https://github.com/Sealos/plotgres/commit/07648759911388605f3eb9a7cce5227c75f44ecc))
* keep the place of an ended query until its process is gone ([#182](https://github.com/Sealos/plotgres/issues/182)) ([60b6d10](https://github.com/Sealos/plotgres/commit/60b6d10979ca26c6372ebee8b6f0190e9a18fd26))
* keep the text of a dialog in view on a phone ([#202](https://github.com/Sealos/plotgres/issues/202)) ([8297b0c](https://github.com/Sealos/plotgres/commit/8297b0cde08c308b61cae98d84289f72576f8444))
* keep the text of a dialog in view on a phone, and correct the guides on backslashes ([8297b0c](https://github.com/Sealos/plotgres/commit/8297b0cde08c308b61cae98d84289f72576f8444))
* make the new features fit together ([#201](https://github.com/Sealos/plotgres/issues/201)) ([75f4dd3](https://github.com/Sealos/plotgres/commit/75f4dd3619472520adba61783d35d73a9f991636))
* show visitors only events that somebody chose ([#196](https://github.com/Sealos/plotgres/issues/196)) ([46876c8](https://github.com/Sealos/plotgres/commit/46876c83fa72b31b47a98e70e419e45674f0bf69))

## [0.4.1](https://github.com/Sealos/plotgres/compare/v0.4.0...v0.4.1) (2026-12-24)


### Fixed

* end every query at its limit, and correct small points ([#179](https://github.com/Sealos/plotgres/issues/179)) ([9d7b4d0](https://github.com/Sealos/plotgres/commit/9d7b4d0078d6b281926a29c172a65ce9da2980a4))

## [0.4.0](https://github.com/Sealos/plotgres/compare/v0.3.0...v0.4.0) (2026-12-24)


### Added

* add a second factor, SSH tunnels and client certificates ([#159](https://github.com/Sealos/plotgres/issues/159)) ([caf3ccb](https://github.com/Sealos/plotgres/commit/caf3ccb63248bbb5c64ba4cd40206c45f11a2ebd))
* add formatted text, tabs, copies and full screen to dashboards ([#156](https://github.com/Sealos/plotgres/issues/156)) ([d6793bd](https://github.com/Sealos/plotgres/commit/d6793bdcda34b8fcf96313aab3fd018911c5160e))
* arrange, format and colour columns, and export to Excel ([#153](https://github.com/Sealos/plotgres/issues/153)) ([5defb3e](https://github.com/Sealos/plotgres/commit/5defb3e3b76e0ad4121e2f671297a5c659648722))
* calculate, use or-conditions and start from other questions without SQL ([#164](https://github.com/Sealos/plotgres/issues/164)) ([15abd8a](https://github.com/Sealos/plotgres/commit/15abd8a09cf601a11a6cc0b1ddf1bda1d462ef2f))
* combine bars and lines, and add a second axis and goals ([#155](https://github.com/Sealos/plotgres/issues/155)) ([d2ebfe6](https://github.com/Sealos/plotgres/commit/d2ebfe6a5e70643cd7b49e5e06c4bb92bd557b96))
* draw maps from PostGIS, coordinates, GeoJSON and polylines ([caf3ccb](https://github.com/Sealos/plotgres/commit/caf3ccb63248bbb5c64ba4cd40206c45f11a2ebd))
* embed private dashboards with signed tokens ([#162](https://github.com/Sealos/plotgres/issues/162)) ([9d8258f](https://github.com/Sealos/plotgres/commit/9d8258f1f8939c0a3579a042a761ae28df57c7c5))
* give groups of people access to connections ([#151](https://github.com/Sealos/plotgres/issues/151)) ([195dfa0](https://github.com/Sealos/plotgres/commit/195dfa023426c4ff03ef7c4231eb48950851a6ae))
* import from Metabase and Redash ([#161](https://github.com/Sealos/plotgres/issues/161)) ([9bbce92](https://github.com/Sealos/plotgres/commit/9bbce9257e1e31e44915312bc27a9939e2fed944))
* keep, compare and restore versions of questions and dashboards ([#160](https://github.com/Sealos/plotgres/issues/160)) ([b892d42](https://github.com/Sealos/plotgres/commit/b892d426765a0c86620febbdc15de4f58b4bd96b))
* let AI applications sign in with OAuth ([#158](https://github.com/Sealos/plotgres/issues/158)) ([e2521d1](https://github.com/Sealos/plotgres/commit/e2521d145bbfe5bbf62a3731461728df0f822864))
* let the database check who runs a query ([#167](https://github.com/Sealos/plotgres/issues/167)) ([119920c](https://github.com/Sealos/plotgres/commit/119920c2a2bedb2bc088cac84863bd9671740d1f))
* measure Plotgres, Metabase and Redash automatically ([#165](https://github.com/Sealos/plotgres/issues/165)) ([7964b21](https://github.com/Sealos/plotgres/commit/7964b21ddc55d391b413baf69e6e4d2c88f8d24d))
* say before an import what ends and who outside sees it ([#174](https://github.com/Sealos/plotgres/issues/174)) ([20cd63a](https://github.com/Sealos/plotgres/commit/20cd63a398f764baebebbdc8d641b838eca2a572))
* say which filters a public link keeps, and correct small points ([#168](https://github.com/Sealos/plotgres/issues/168)) ([687a0a3](https://github.com/Sealos/plotgres/commit/687a0a3095266d2db089f2d9a1b5edf580f27ab5))
* send alerts and reports to webhooks and Microsoft Teams ([#157](https://github.com/Sealos/plotgres/issues/157)) ([820a3ec](https://github.com/Sealos/plotgres/commit/820a3ec529cd3f98df9fff462b66c5b8502a81a5))


### Fixed

* follow what a real Metabase and Redash do when importing ([#173](https://github.com/Sealos/plotgres/issues/173)) ([45ce769](https://github.com/Sealos/plotgres/commit/45ce769aa518fca2284b31dd6623409832a69427))
* keep a cleared search cleared when a filter is pressed ([#176](https://github.com/Sealos/plotgres/issues/176)) ([5e7da48](https://github.com/Sealos/plotgres/commit/5e7da48c4895848e56afd38763e74c315d31a453))
* keep a search cleared when a filter is pressed at once ([5e7da48](https://github.com/Sealos/plotgres/commit/5e7da48c4895848e56afd38763e74c315d31a453))
* keep values of charts readable, and say when a schedule stops ([#178](https://github.com/Sealos/plotgres/issues/178)) ([25908ee](https://github.com/Sealos/plotgres/commit/25908eeeae6bc661322aa7120d0d95b9b5ad117c))
* let copies, maps, formulas and tabs work together ([#172](https://github.com/Sealos/plotgres/issues/172)) ([763ad9d](https://github.com/Sealos/plotgres/commit/763ad9d9c4eaa4d24d224b245b7f0feb0d4e0305))


### Faster

* plan the statements of a card once, and hold less memory for answers that wait ([#177](https://github.com/Sealos/plotgres/issues/177)) ([1c4ab11](https://github.com/Sealos/plotgres/commit/1c4ab11aa7a72f4d5c899c50bfd75d1701afa0fa))
* stay quick with many questions and on small servers ([#163](https://github.com/Sealos/plotgres/issues/163)) ([d40ac68](https://github.com/Sealos/plotgres/commit/d40ac68b3241b1363392e2c7e8525340c4d812a2))

## [0.3.0](https://github.com/Sealos/plotgres/compare/v0.2.0...v0.3.0) (2026-12-23)


### Added

* add a public API with tokens and an MCP server ([#118](https://github.com/Sealos/plotgres/issues/118)) ([4b06dd2](https://github.com/Sealos/plotgres/commit/4b06dd22588e1ef2c74a83d4227924ed07384245))
* attach programs for Linux and macOS to releases ([#121](https://github.com/Sealos/plotgres/issues/121)) ([7752e16](https://github.com/Sealos/plotgres/commit/7752e169ae7fc81606b8d5ef562326f27b9ee398))
* build questions and dashboards from an AI application ([#142](https://github.com/Sealos/plotgres/issues/142)) ([8f10dd4](https://github.com/Sealos/plotgres/commit/8f10dd4e5adda31c571b089c6699dd1dc1bb84ac))
* calculate shares and ranks, fill periods and read JSON in the builder ([#117](https://github.com/Sealos/plotgres/issues/117)) ([8e04678](https://github.com/Sealos/plotgres/commit/8e0467850c7432798a4c36313492107a73b9824d))
* choose from lists, several values and periods in filters ([#139](https://github.com/Sealos/plotgres/issues/139)) ([60eb65e](https://github.com/Sealos/plotgres/commit/60eb65eff0beeccbfabf4209a8ded2605c541088))
* choose the name of the schema that Plotgres uses ([a002ff3](https://github.com/Sealos/plotgres/commit/a002ff36fe409f4e33e9ee95060af2554564cf13))
* combine several databases with postgres_fdw ([#119](https://github.com/Sealos/plotgres/issues/119)) ([79a00cc](https://github.com/Sealos/plotgres/commit/79a00cc46a4b299e04abb09b2ba4feb3b717b299))
* give roles and access to groups of the sign-in provider ([#122](https://github.com/Sealos/plotgres/issues/122)) ([6bd1f2b](https://github.com/Sealos/plotgres/commit/6bd1f2b53dc156c1f62deabc76a0fd78689ddb7f))
* open the question of a chart with the filters, and show SQL in colours ([#147](https://github.com/Sealos/plotgres/issues/147)) ([e1d836d](https://github.com/Sealos/plotgres/commit/e1d836d3e3133508c589ee657af4bb87eac6e690))
* organise questions and dashboards in folders and tags ([a002ff3](https://github.com/Sealos/plotgres/commit/a002ff36fe409f4e33e9ee95060af2554564cf13))
* search the history, preview tables and check accessibility ([#116](https://github.com/Sealos/plotgres/issues/116)) ([ccfe15c](https://github.com/Sealos/plotgres/commit/ccfe15cd5933d243782b178648ba2efb46807787))
* send dashboards by email and to Slack on a schedule ([a002ff3](https://github.com/Sealos/plotgres/commit/a002ff36fe409f4e33e9ee95060af2554564cf13))
* show dashboards by public link and in iframes ([a002ff3](https://github.com/Sealos/plotgres/commit/a002ff36fe409f4e33e9ee95060af2554564cf13))
* show questions over two databases in the demo ([#141](https://github.com/Sealos/plotgres/issues/141)) ([f6237cd](https://github.com/Sealos/plotgres/commit/f6237cd57acde9e2635c6277eba1b6c5056d08cb))
* show which tables a public link uses ([#146](https://github.com/Sealos/plotgres/issues/146)) ([ff2c6b6](https://github.com/Sealos/plotgres/commit/ff2c6b61ada8ab4f7371eeaea92b259409b072c2))
* sign in with SAML ([a002ff3](https://github.com/Sealos/plotgres/commit/a002ff36fe409f4e33e9ee95060af2554564cf13))
* suggest the values of a column in the SQL editor ([#143](https://github.com/Sealos/plotgres/issues/143)) ([da5e6b0](https://github.com/Sealos/plotgres/commit/da5e6b09c9b3e0d46bbdb616062f64151a9bf301))


### Fixed

* check the access again before test messages and cancelling ([#115](https://github.com/Sealos/plotgres/issues/115)) ([73374fe](https://github.com/Sealos/plotgres/commit/73374fe4d7f2b41021e3d1233ee6e50d782ccc00))
* close a tab with a click on its button ([#124](https://github.com/Sealos/plotgres/issues/124)) ([6075047](https://github.com/Sealos/plotgres/commit/6075047d2744d7f7dcbb05075d5fed919f3841d9))
* do not take a value that only has the typed text inside ([#140](https://github.com/Sealos/plotgres/issues/140)) ([4cfcff3](https://github.com/Sealos/plotgres/commit/4cfcff344bf3163cadf4578cdb1f817ebe06c945))
* watch the right row in alerts, and say what an answer leaves out ([#120](https://github.com/Sealos/plotgres/issues/120)) ([fca1181](https://github.com/Sealos/plotgres/commit/fca11812873aac5028d406a0c602917e740abe54))

## [0.2.0](https://github.com/Sealos/plotgres/compare/v0.1.0...v0.2.0) (2026-12-23)


### Added

* add a live demo that runs in the browser ([#94](https://github.com/Sealos/plotgres/issues/94)) ([bd438d1](https://github.com/Sealos/plotgres/commit/bd438d188ff5f060cf4fac61a4fca00f51d75e16))
* add a Terraform module ([#79](https://github.com/Sealos/plotgres/issues/79)) ([bc54c84](https://github.com/Sealos/plotgres/commit/bc54c843ff3b097e21796a4df6bb3c10b0e4a68b))
* add KPI cards, pivot tables, grouped charts and chart settings ([#85](https://github.com/Sealos/plotgres/issues/85)) ([6fe3a3c](https://github.com/Sealos/plotgres/commit/6fe3a3c6dc23f3b063df63e5b31c9ecadc46fed4))
* build questions without SQL ([#74](https://github.com/Sealos/plotgres/issues/74)) ([e35955e](https://github.com/Sealos/plotgres/commit/e35955ec13a017b45e2dc7c122927fc353735d70))
* close dialogs with a click outside ([#99](https://github.com/Sealos/plotgres/issues/99)) ([adb0b56](https://github.com/Sealos/plotgres/commit/adb0b56e301a5c6215c7b03a6bb8738c81eeead0))
* filter dashboards ([#83](https://github.com/Sealos/plotgres/issues/83)) ([a73a449](https://github.com/Sealos/plotgres/commit/a73a4499fe5163ce2202dfee889be579df50fa2b))
* redesign the app ([#93](https://github.com/Sealos/plotgres/issues/93)) ([e357f1a](https://github.com/Sealos/plotgres/commit/e357f1a9bbaa305efa4dae82ec7ea22ea6f037f6))
* run questions on a schedule ([#92](https://github.com/Sealos/plotgres/issues/92)) ([99d2421](https://github.com/Sealos/plotgres/commit/99d2421778a0f0fa5731a690ccb8fac3e4ccb741))
* run scheduled jobs in PostgreSQL ([#81](https://github.com/Sealos/plotgres/issues/81)) ([545b1aa](https://github.com/Sealos/plotgres/commit/545b1aacdd5fbf905255daefc25fbb9d931b17d2))
* send alerts on results of questions ([#96](https://github.com/Sealos/plotgres/issues/96)) ([f401ba0](https://github.com/Sealos/plotgres/commit/f401ba0cacf127504cedb1447c66cd4914d34160))
* send invitations and password links by email ([#90](https://github.com/Sealos/plotgres/issues/90)) ([766dec4](https://github.com/Sealos/plotgres/commit/766dec42d2bf106c7f3634495d99ee543ba14585))
* send messages to Slack ([#95](https://github.com/Sealos/plotgres/issues/95)) ([2e2ec7b](https://github.com/Sealos/plotgres/commit/2e2ec7b5cc762540e3992ceaf9837fa52714f07b))
* sign in with Google, Microsoft and OpenID Connect ([#89](https://github.com/Sealos/plotgres/issues/89)) ([4cb8db9](https://github.com/Sealos/plotgres/commit/4cb8db925598cd876ff94a6d3a0353486277ec75))


### Fixed

* end access at once, and refuse roles that can run programs ([#87](https://github.com/Sealos/plotgres/issues/87)) ([7c6c5c2](https://github.com/Sealos/plotgres/commit/7c6c5c2c8de9bb82d09d74c49f21e6f0dc506bb1))
* keep results in tabs that were opened before an update ([#98](https://github.com/Sealos/plotgres/issues/98)) ([ccb3a62](https://github.com/Sealos/plotgres/commit/ccb3a628f31379821eff5850dea427c58d952a23))

## 0.1.0 (2026-12-22)


### Added

* add a Helm chart ([#63](https://github.com/Sealos/plotgres/issues/63)) ([03896d3](https://github.com/Sealos/plotgres/commit/03896d3c436f5ba182278d883d02f04caa4b155b))
* add authentication, sessions and user administration ([#45](https://github.com/Sealos/plotgres/issues/45)) ([c70a07b](https://github.com/Sealos/plotgres/commit/c70a07b7e983214e73923a31b0cc47a2d93215ab))
* add connection security and the query engine ([#46](https://github.com/Sealos/plotgres/issues/46)) ([f374ca4](https://github.com/Sealos/plotgres/commit/f374ca44dbd9f6deb17000179b1e4c0a9bffe56c))
* add connections, questions, dashboards and running queries ([#65](https://github.com/Sealos/plotgres/issues/65)) ([b7483d6](https://github.com/Sealos/plotgres/commit/b7483d651cebb4ca2105dd8cf03f2b565668b00a))
* add schema introspection ([#48](https://github.com/Sealos/plotgres/issues/48)) ([fd1f17e](https://github.com/Sealos/plotgres/commit/fd1f17e59f911d295c2dc1adde67bb902f68d0b5))
* add the interface design and components ([#49](https://github.com/Sealos/plotgres/issues/49)) ([ef19fe6](https://github.com/Sealos/plotgres/commit/ef19fe6934ace5ddaa8e5d11d856a42ab8d6a1e8))
* add the SQL editor, schema browser and query plans ([#62](https://github.com/Sealos/plotgres/issues/62)) ([3c435d6](https://github.com/Sealos/plotgres/commit/3c435d689d008d437b1c80225aac3de24326b7e4))
* add the visual query builder engine ([#61](https://github.com/Sealos/plotgres/issues/61)) ([22fa26a](https://github.com/Sealos/plotgres/commit/22fa26ac002498b7b3a72c928177ac6f09ec6321))
* connect databases, run and save questions, and build dashboards ([#67](https://github.com/Sealos/plotgres/issues/67)) ([dbb1551](https://github.com/Sealos/plotgres/commit/dbb15519ca763aed81e2310d736d03722576947d))
* keep an audit log, clean up the history, and show running queries ([#71](https://github.com/Sealos/plotgres/issues/71)) ([98d2fa0](https://github.com/Sealos/plotgres/commit/98d2fa0a3ded58b639214f93489920c2b7408e2c))
* manage users, their access and their own accounts ([#68](https://github.com/Sealos/plotgres/issues/68)) ([c5ebc77](https://github.com/Sealos/plotgres/commit/c5ebc77f87d5fa4def047c7a8e93f01c230babdb))


### Fixed

* allow databases on the own computer with OrbStack, and explain refused addresses ([#69](https://github.com/Sealos/plotgres/issues/69)) ([3b774d7](https://github.com/Sealos/plotgres/commit/3b774d7203d336c0968486b1cdedf11be7cde9f3))
