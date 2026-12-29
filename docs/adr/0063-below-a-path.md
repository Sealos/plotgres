# 63. Plotgres below a path

Status: accepted. It changes a part of [ADR 34](0034-sign-in-for-applications.md), which has addresses at the root of the host.

## Context

Plotgres worked only at the root of a host. There are two reasons to put it below a path, such as `https://example.com/analytics`: a reverse proxy that serves several things on one host, and a program that has Plotgres as a part of it, such as an Express app with `app.use("/analytics", …)`.

Three things made it hard. The browser gets files with addresses that the build wrote into them. Some of what the server sends has to be the whole address, and some only the origin, and both were one text. And everything on one host shares an origin, which is the only border that browsers know between applications.

## Decision

**The path is that of `PLOTGRES_PUBLIC_URL`.** There is no other setting, because two could contradict each other. It can have only characters that need no escaping in an address, in a cookie and in HTML. So no code after `address.Parse` has to escape it. `/healthz` and `/readyz` are refused, because the health checks are there.

**Requests arrive with the whole path, and the server takes it off** in one place, `internal/server/path.go`, before anything else reads it. Routes, limits and error pages know nothing of it. What is outside gets 404 in every case, with the same headers and in the log, but without its path, which can be from another application.

- `/analytics` redirects to `/analytics/`, because the addresses of the web app begin with that.
- An address with `//` or `..` is redirected by `path.go` itself. The router of Go would do it without the path.
- `/healthz` and `/readyz` answer at the root too. An orchestrator and `plotgres healthcheck` need to know no path.

**The two kinds of address have types.** `address.Public` cannot be added to a text. `To(path)` gives a link, and `Origin()` what browsers compare, which has a type of its own. Every place in the code had to choose one when the type came, and so does every new one.

**One build works below every path.** Vite makes it with `base: "./"`, so that scripts, styles and pictures find each other from where they are. Those files stay as they were built and compressed, and are kept for ever. Only pages have addresses that begin at the root: the server sends the same page for `/analytics/` and `/analytics/dashboards/1`, so an address from where the page is would be wrong. When it starts, the server puts the path before those and adds `data-path` to `<html>`. It compresses the pages again with gzip. At the root, it sends the files of the build as before, also those with Brotli.

The web app reads `data-path` in `src/address.ts`, and gets from there every address for the server, for people and for the router. `theme.js` and the page for SAML read it themselves, because they run without the app.

**Cookies have the path**, so that the browser sends them to nothing else on the host. Browsers accept the prefix `__Host-` only with `Path=/`, so it is `__Secure-` below a path.

**The storage of the browser has the path in each name**, as in `plotgres:/analytics:theme`. Two Plotgres on one host would otherwise delete each other's drafts at every sign-out. It also means that someone chooses light or dark in each of them. At the root, the names stay as they are.

**The descriptions for applications that sign in follow the standards.** [RFC 8414](https://www.rfc-editor.org/rfc/rfc8414) and [RFC 9728](https://www.rfc-editor.org/rfc/rfc9728) put `/.well-known/…` between the host and the path, so they are outside of the path, and a proxy has to pass them on. The issuer and the resource have the path. The same descriptions also answer below the path, as every route does, for programs that look there.

**The guide says plainly that sharing a host is a risk.** [Security](../security.md#other-applications-on-the-same-host) begins with it, and recommends a host name of its own.

## Other ways

- **A setting of its own for the path** would be one more thing that has to fit the public address.
- **A header such as `X-Forwarded-Prefix`** needs no setting. But anyone can send it, links in emails have no request, and the cookie would depend on it.
- **To let the proxy take off the path** is what many proxies do by default. The server could then not tell a request with a wrong path from a right one, and two settings, one here and one there, have to agree without anyone noticing if they do not.
- **`<base href>`** would need no change to the files. Our content security policy forbids it, because one that an attacker adds sends every address elsewhere. It would also break links to a part of the same page.
- **To replace a mark in all files at the start** changes files that browsers keep for ever, needs about 480 files to be compressed again, and Brotli is not in the standard library of Go.
- **To build once for each path** is what Vite expects. Nobody could then use the image as it is.
- **To keep `__Host-` with `Path=/`** protects from other hosts of the domain. But the session would go to every other application of the host, whose servers and logs are not ours. That is the greater risk, because it needs no attacker.
- **`Path` in the policy for scripts**, as in `script-src https://example.com/analytics/`, would keep a page of Plotgres from loading a script of another application. It protects little, because that application can do the same without loading anything into a page, and it breaks whoever opens Plotgres at a second address.
- **To refuse a path** and ask for a host name is what we did. It is safer, but people who own a whole host lose nothing by it, and an Express app cannot do it.

## Consequences

- Below a path, pages have no copy with Brotli. A page has about 1 KB, so it makes no difference.
- The names of all scripts change once with this version, as with most versions.
- Another host of the domain can set a cookie with the same name below a path. `__Host-` prevented it, and still does at the root.
- One Plotgres below the path of another gets the cookie of the outer one. The guide says not to do that.
- The development server of Vite is always at the root. `make e2e E2E_PATH=/analytics` tests the real build below a path, and every test fails if a page asks for something outside of it.
