/*
 * Where Plotgres is. It can be below a path, such as /analytics, which is known only when the server starts. The server
 * writes it into each page, see internal/server/path.go. Everything that asks the server, leads to a page or keeps
 * something in the browser gets its address or its name here.
 *
 * public/theme.js and internal/saml/continue.js read the path too, because they run without the app.
 */

/** Without a slash at the end, and empty at the root of the host. */
const { path = "" } = document.documentElement.dataset;

/**
 * What the addresses of all pages begin with. It ends with a slash. The demo on the website is below a path that its build
 * knows, but its server, which runs in the browser, is not.
 */
export const pagesBegin = path !== "" ? `${path}/` : import.meta.env.BASE_URL === "./" ? "/" : import.meta.env.BASE_URL;

/** The address of a page, such as /dashboards/1, for a link that the router does not make. */
export const pageAddress = (page: string): string => pagesBegin + page.slice(1);

/** The address of a route of the server on this host, such as /api/dashboards. */
export const onServer = (route: string): string => path + route;

/** The same with the host, for people and programs elsewhere. Without a route, it is the address of Plotgres. */
export const fromElsewhere = (route = ""): string => window.location.origin + path + route;

/** The path of the present page or of another address on this host, as the routes of the app have it. */
export const withoutPath = (address: string): string => (address.startsWith(`${path}/`) ? address.slice(path.length) : address);

/** The name of something in the storage of the browser. Two Plotgres on one host share the storage, but not their names. */
export const storageName = (name: string): string => (path === "" ? `plotgres.${name}` : `plotgres:${path}:${name}`);
