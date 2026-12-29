# Behind a reverse proxy

<!--
title: Plotgres behind a reverse proxy: Caddy and nginx
description: Put Plotgres behind Caddy, nginx or another reverse proxy with HTTPS, on a host of its own or below a path, and check that it works.
-->

To let other people use Plotgres, put a reverse proxy in front of it. The proxy handles HTTPS. Plotgres itself speaks only plain HTTP.

## Two required settings

Set both when you add a proxy, whichever proxy you use. Then create the container again, because a restart keeps the old values.

**`PLOTGRES_PUBLIC_URL`** is the address that people type, for example `https://plotgres.example.com`. The [installation](installation.md) sets it to `http://localhost:8080`, so **you must change it to the `https://` address**. With an `http://` address, everything seems to work, but the session cookie has no protection: browsers also send it without encryption, and other hosts of your domain can replace it. Plotgres also compares this address with the origin that the browser sends, and so refuses requests that another site makes in the name of your users.

**`PLOTGRES_TRUSTED_PROXIES`** is the address of the proxy, as Plotgres sees it. Behind a proxy, every request seems to come from the proxy. The address of the person is only in the `X-Forwarded-For` header, and anyone can write anything in that header. Plotgres therefore believes it only when the request comes from a proxy in this list.

- If you do not set it, all people share one address. Plotgres slows down an address after too many failed attempts to sign in, so one attacker can keep everybody out.
- If you set it too wide, for example `0.0.0.0/0`, an attacker can invent a new address for each attempt. Trust the proxy alone, not its whole network.

## Example with Caddy

[Caddy](https://caddyserver.com) gets and renews the certificate by itself. This example extends the [Compose installation](installation.md#with-a-new-postgresql). The name must point to your server, and ports 80 and 443 must be reachable from the internet. It needs Docker Engine 27 or later and Compose 2.24 or later, on Linux.

Save this as `compose.override.yaml`, next to `compose.yaml`. Compose reads both files:

```yaml
services:
  plotgres:
    environment:
      PLOTGRES_PUBLIC_URL: https://plotgres.example.com
      PLOTGRES_TRUSTED_PROXIES: 172.30.0.250, fd7a:3c1e:9b52::250
    ports: !reset []

  caddy:
    image: caddy:2-alpine
    command: caddy reverse-proxy --from plotgres.example.com --to plotgres:8080
    ports: ["80:80", "443:443"]
    volumes: ["caddy:/data"]
    networks:
      default:
        ipv4_address: 172.30.0.250
        ipv6_address: fd7a:3c1e:9b52::250
    depends_on: [plotgres]
    restart: unless-stopped

networks:
  default:
    enable_ipv6: true
    ipam:
      config:
        - subnet: 172.30.0.0/24
        - subnet: fd7a:3c1e:9b52::/64

volumes:
  caddy:
```

Replace `plotgres.example.com` in both places. Then stop the old containers, because their network changes, and start again. This keeps the data:

```sh
docker compose down && docker compose up --detach --wait
```

- `ports: !reset []` removes the published port of Plotgres, so that nobody can go around the proxy.
- The fixed addresses let Plotgres trust Caddy and nothing else. If one of the networks is in use on your machine, choose another private one, and change it everywhere in the file.
- **Keep `enable_ipv6`.** Docker's default networks have only IPv4. Docker then passes on visitors who come over IPv6 with one address, that of its own gateway. One attacker could block signing in for all of them. If your server cannot use IPv6 at all, remove the three IPv6 addresses and `enable_ipv6`, and make sure that the name has no `AAAA` record.

Now [check it](#check-it). Then you can [invite colleagues](getting-started.md#invite-a-colleague). Open Plotgres at its `https://` address when you do, because the links that you copy start with the address in your browser.

## Other proxies

Any reverse proxy works if it does three things:

- It serves Plotgres at the root of a host name of its own, or [below a path](#below-a-path).
- It adds the address of the client to `X-Forwarded-For`, or replaces the header.
- It waits long enough for an answer. The app gets something from a query every 15 seconds, but a script only if it [asks for it](api.md#result-stream), an export sends nothing before its first row, and a built question nothing while Plotgres reads the tables of the database. Both can first wait up to 5 minutes for other queries of the same person. So allow at least 5 minutes more than the longest time limit of your connections.

If the proxy runs in a container, connect it as in the example with Caddy: a network with IPv6, a fixed address for the proxy, and no published port for Plotgres.

### nginx on the same machine

This is the part of the nginx configuration that forwards the requests. It belongs in the `server` block that has your certificate:

```nginx
location / {
    proxy_pass http://127.0.0.1:8080;
    proxy_set_header Host $http_host;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_read_timeout 1h; # Otherwise nginx gives up after 60 seconds without data.
}
```

If nginx runs on the host and Plotgres in Docker, Plotgres does not see `127.0.0.1`. It sees the gateway of the Docker network. That address is the one to trust.

**With Compose**, save this as `compose.override.yaml` and replace the name. It gives the gateway a fixed address:

```yaml
services:
  plotgres:
    environment:
      PLOTGRES_PUBLIC_URL: https://plotgres.example.com
      PLOTGRES_TRUSTED_PROXIES: 172.30.0.1

networks:
  default:
    ipam:
      config: [{ subnet: 172.30.0.0/24, gateway: 172.30.0.1 }]
```

Then create the containers and their network again. This keeps the data:

```sh
docker compose down && docker compose up --detach --wait
```

**With `docker run`**, print the gateway:

```sh
docker inspect --format '{{range .NetworkSettings.Networks}}{{.Gateway}}{{end}}' plotgres
```

Open `plotgres.env` in an editor. Change `PLOTGRES_PUBLIC_URL` to your `https://` address, and add a line `PLOTGRES_TRUSTED_PROXIES=` with the gateway. Remove the container with `docker rm --force plotgres`, and run your `docker run` command again.

In both cases, keep the port published on `127.0.0.1` only. Otherwise people can go around nginx. This is for Docker on Linux. Docker Desktop changes the addresses, so it is not suited for a server.

## Below a path

One host can have Plotgres and other things, for example with Plotgres at `https://example.com/analytics`. Set `PLOTGRES_PUBLIC_URL` to that whole address. There is no other setting.

**A host name of its own is safer.** Every application on the same host can act as the people who are signed in to Plotgres. [Security](security.md#other-applications-on-the-same-host) explains it.

The proxy must pass on these, **with the whole path**. Plotgres takes `/analytics` off itself, and answers 404 if the proxy did it:

| Address | For |
|---|---|
| `/analytics` and everything below `/analytics/` | Plotgres |
| `/.well-known/oauth-protected-resource/analytics/api/mcp` and `/.well-known/oauth-authorization-server/analytics` | Only [applications that connect by signing in](#applications-in-the-cloud). The standards put them there, and not below the path |

With Caddy, put this into a `Caddyfile`. In the [example above](#example-with-caddy), mount it as `/etc/caddy/Caddyfile` and leave out `command`:

```text
example.com {
    @plotgres path /analytics /analytics/* /.well-known/oauth-protected-resource/analytics/* /.well-known/oauth-authorization-server/analytics
    reverse_proxy @plotgres plotgres:8080
    # What else is on this host goes here.
}
```

With nginx, use this in place of `location /`:

```nginx
location /analytics/ {
    proxy_pass http://127.0.0.1:8080; # Nothing after the port, not even a slash: it would take off the path.
    proxy_set_header Host $http_host;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_read_timeout 1h; # Otherwise nginx gives up after 60 seconds without data.
}

# Only for applications that connect by signing in.
location ~ ^/\.well-known/oauth-(protected-resource|authorization-server)/analytics(/|$) {
    proxy_pass http://127.0.0.1:8080;
    proxy_set_header Host $http_host;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
}
```

nginx itself redirects `/analytics` to `/analytics/`. The addresses in the rest of this guide then have the path too, for example `/analytics/api/incoming-events/`.

If the page stays empty, or the log of the browser shows 404 for files below `/assets/`, the proxy takes off the path, or `PLOTGRES_PUBLIC_URL` has another one.

## Public links

If you use [public links](sharing.md), the proxy must pass on the header `Plotgres-Link`, and must not add `X-Frame-Options` to `/embed` or replace its `Content-Security-Policy`. For dashboards [in other sites](embedding.md), the same holds for the header `Plotgres-Embed` and `/embed/signed`. The link itself is never in the address that the proxy sees. Do not log these headers.

If you let only some networks reach Plotgres, these are the addresses that visitors need: `/shared`, `/embed`, `/shared-theme.js`, `/icon.svg`, `/assets/` and `/api/public/`. For signed tokens, they are `/embed/signed` and `/api/embed/` in place of `/shared`, `/embed` and `/api/public/`.

Programs that [send events](daily-use.md#event-markers) need `/api/incoming-events`, and `/api/incoming-events/` if they have the secret at the end of the address.

## Leave secrets out of the log

[Programs that cannot send a header](daily-use.md#event-markers) have the secret of their address for events at the end of the address. Plotgres does not log it, but most proxies log whole addresses. With nginx, turn the log off there, with the same lines for the proxy as in `location /`:

```nginx
location /api/incoming-events/ {
    access_log off;
    # The lines of location / go here too.
}
```

The log of Plotgres still has each of these requests, with its time, its status and where it came from. The error log of nginx can have the address if Plotgres does not answer. If that matters to you, let the programs use the header `Authorization`.

## Applications in the cloud

An [AI application in the cloud](public-api.md#connect-by-signing-in) needs these addresses: `/api/mcp`, `/api/oauth/token`, `/.well-known/oauth-protected-resource/api/mcp` and `/.well-known/oauth-authorization-server`. Its people open the page to sign in themselves, in their browser. So the rest of Plotgres can stay inside your network. Many companies say from which networks their applications come, so you can let in only those.

Some proxies answer addresses below `/.well-known/` themselves, for example for certificates. They have to pass these two on. If Plotgres is [below a path](#below-a-path), both end with it, or have it in the middle: see the table there.

## In a Node.js application

If Plotgres is [a part of your application](node.md), the proxy is in front of that application. Pass on the same addresses, and [name the proxy](node.md#the-address-of-the-client) in the settings of Plotgres or of your framework.

## Check it

**The cookie.** Sign in through the proxy with your own account. If the password contains `"` or `\`, write a `\` before each of them. The command shows the attributes of the cookie, but not its value:

```sh
curl --silent --show-error --output /dev/null --dump-header - https://plotgres.example.com/api/session \
  --header 'Content-Type: application/json' --data @- <<'END' | grep -iE '^(HTTP|set-cookie)' | sed 's/session=[^;]*/session=.../'
{"email": "ada@example.com", "password": "..."}
END
```

The answer must have the prefix `__Host-` and the word `Secure`:

```text
HTTP/2 200
set-cookie: __Host-plotgres_session=...; Path=/; Max-Age=2592000; HttpOnly; Secure; SameSite=Lax
```

If Plotgres is [below a path](#below-a-path), the prefix is `__Secure-`, and `Path` is that path.

If one of them is missing, `PLOTGRES_PUBLIC_URL` still has an `http://` address, or the container was not created again. If there is no cookie at all, signing in failed: the first line has the status.

**The address of visitors.** Fail to sign in once, on purpose. Do this from another machine, not from the server:

```sh
curl https://plotgres.example.com/api/session \
  --header 'Content-Type: application/json' \
  --data '{"email": "nobody@example.com", "password": "wrong"}'
```

Then look at the log on the server. With `docker run`, use `docker logs plotgres 2>&1` instead:

```sh
docker compose logs plotgres | grep api/session | tail -n 1
```

The `client_ip` must be the address of the other machine, not that of the proxy or of a Docker network. If your server has IPv6, do it twice: add `--ipv4` to `curl`, then `--ipv6`.
