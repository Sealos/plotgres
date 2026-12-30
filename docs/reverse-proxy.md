# Behind a reverse proxy

<!--
title: Plotgres behind a reverse proxy: Caddy and nginx
description: Run Plotgres with HTTPS behind Caddy, nginx or another reverse proxy, on its own host name or below a path, and check that the setup is right.
-->

To give other people access to Plotgres, put a reverse proxy with HTTPS in front of it, such as [Caddy](#example-with-caddy), [nginx](#nginx-on-the-same-machine) or [any other](#other-proxies). Plotgres itself only speaks plain HTTP.

## Two required settings

Plotgres needs both of these env variables behind any proxy. After you change them, recreate the container, because a restart keeps the old values.

`PLOTGRES_PUBLIC_URL` is the address that people open, for example `https://plotgres.example.com`. The [installation](installation.md) sets it to `http://localhost:8080`, so **you must change it to the `https://` address**. If you leave it at `http://`, Plotgres may seem to work, but the session cookie isn't protected: browsers also send it over unencrypted connections, and other hosts in your domain can overwrite it. Plotgres also uses this address for links in emails and messages, and to recognize requests from its own pages if the proxy changes the `Host` header.

`PLOTGRES_TRUSTED_PROXIES` is the address of the proxy as Plotgres sees it. Behind a proxy, every connection comes from the proxy, and the visitor's address is only in the `X-Forwarded-For` header. Anyone can send that header, so Plotgres reads it only if the request comes from an address in this list.

- If you don't set it, all visitors share the proxy's address. Plotgres slows down sign-ins from an address after too many failed attempts, so a single attacker can lock everyone out.
- If you set it too wide, for example to `0.0.0.0/0`, an attacker can fake a different address for each attempt. Trust only the proxy itself, not its whole network.

## Example with Caddy

[Caddy](https://caddyserver.com) gets and renews the certificate for you. This example extends the [Compose installation](installation.md#with-a-new-postgresql) and needs Linux with Docker Engine 27 or later and Compose 2.24 or later. The host name must point to your server, and ports 80 and 443 must be reachable from the internet.

Save this as `compose.override.yaml` next to `compose.yaml`. Compose reads both files:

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

Replace `plotgres.example.com` in both places. The network changes too, so take the old containers down before you start the new ones. This keeps your data:

```sh
docker compose down && docker compose up --detach --wait
```

- `ports: !reset []` removes the published port of Plotgres, so nobody can bypass the proxy.
- The fixed addresses let Plotgres trust Caddy and nothing else. If your machine already uses one of these subnets, choose another private one and change it everywhere in the file.
- Keep `enable_ipv6`. Docker's default networks only have IPv4, so all IPv6 visitors would seem to come from Docker's own gateway, and a single attacker could lock them all out. If your server can't use IPv6 at all, remove `enable_ipv6` and the three IPv6 addresses, and make sure that the host name has no `AAAA` record.

Now [check the setup](#check-it). After that, you can [invite colleagues](getting-started.md#invite-a-colleague). Open Plotgres at its `https://` address to do so, because the links you copy start with the address in your browser.

## Other proxies

Any reverse proxy works if it meets these requirements:

- It serves Plotgres at the root of its own host name, or [below a path](#below-a-path).
- It appends the client's address to `X-Forwarded-For`, or replaces the header with it.
- Its read timeout is at least 5 minutes longer than the longest time limit of your connections.

The timeout has to be that long because some responses send nothing until the first row. In the app, Plotgres sends a sign of life every 15 seconds while a query runs. Scripts only get it if they [ask for it](api.md#result-stream), and exports never do. A question from the visual query builder also gets none while Plotgres looks up the tables and columns of the database. On top of that, a query can wait up to 5 minutes for other queries of the same person before it starts.

If the proxy runs in a container, connect it as in the Caddy example: a network with IPv6, a fixed address for the proxy, and no published port for Plotgres.

### nginx on the same machine

Add this to the `server` block that has your certificate:

```nginx
location / {
    proxy_pass http://127.0.0.1:8080;
    proxy_set_header Host $http_host;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_read_timeout 1h; # Otherwise nginx gives up after 60 seconds without data.
}
```

If nginx runs on the host and Plotgres in Docker, Plotgres sees requests from the gateway of the Docker network and not from `127.0.0.1`, so the gateway is the address to trust.

With Compose, save this as `compose.override.yaml` and replace the host name. It gives the gateway a fixed address:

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

Then recreate the containers and their network. This keeps your data:

```sh
docker compose down && docker compose up --detach --wait
```

With `docker run`, print the address of the gateway:

```sh
docker inspect --format '{{range .NetworkSettings.Networks}}{{.Gateway}}{{end}}' plotgres
```

In `plotgres.env`, change `PLOTGRES_PUBLIC_URL` to your `https://` address and set `PLOTGRES_TRUSTED_PROXIES` to the address of the gateway. Remove the container with `docker rm --force plotgres`, and run your `docker run` command again.

In both cases, keep the port published on `127.0.0.1` only, or people can bypass nginx. These steps are for Docker on Linux. Docker Desktop changes the addresses, so don't use it for a server.

## Below a path

Plotgres can share a host with other applications, for example at `https://example.com/analytics`. Set `PLOTGRES_PUBLIC_URL` to the whole address, including the path. Plotgres needs no other setting for this.

**Use a separate host name if you can.** Any other application on the same host can act as the people who are signed in to Plotgres, as [Security](security.md#other-applications-on-the-same-host) explains.

The proxy must forward these addresses with the path unchanged. Plotgres removes `/analytics` itself, and returns 404 if the proxy has already removed it:

| Address | For |
|---|---|
| `/analytics` and everything below `/analytics/` | Plotgres |
| `/.well-known/oauth-protected-resource/analytics/api/mcp` and `/.well-known/oauth-authorization-server/analytics` | Only [applications that connect by signing in](#applications-in-the-cloud). The OAuth standards require them at the root of the host |

With Caddy, put this into a `Caddyfile`. In the [example above](#example-with-caddy), mount it as `/etc/caddy/Caddyfile` and remove `command`:

```text
example.com {
    @plotgres path /analytics /analytics/* /.well-known/oauth-protected-resource/analytics/* /.well-known/oauth-authorization-server/analytics
    reverse_proxy @plotgres plotgres:8080
    # What else is on this host goes here.
}
```

With nginx, use this instead of `location /`:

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

nginx redirects `/analytics` to `/analytics/` automatically.

The addresses in the rest of this page then start with the path too, for example `/analytics/api/incoming-events/`.

If the page stays blank, or the browser console shows 404 errors for files in `/assets/`, either the proxy removes the path or `PLOTGRES_PUBLIC_URL` has a different one.

## Public links

For [public links](sharing.md), the proxy must forward the `Plotgres-Link` header. It must not add `X-Frame-Options` to `/embed` or replace its `Content-Security-Policy`. For [signed embedding](embedding.md), the same applies to the `Plotgres-Embed` header and `/embed/signed`.

Don't log these two headers, because they contain the secret of the link or the token. The request URL never contains either.

If you restrict which networks can reach Plotgres, visitors still need these addresses:

- For public links: `/shared`, `/embed`, `/api/public/`, `/shared-theme.js`, `/icon.svg` and `/assets/`.
- For signed embedding: `/embed/signed`, `/api/embed/`, `/shared-theme.js`, `/icon.svg` and `/assets/`.

Programs that [send events](daily-use.md#event-markers) need `/api/incoming-events`, or everything below `/api/incoming-events/` if they put the secret in the URL.

## Leave secrets out of the log

[Programs that can't send a header](daily-use.md#event-markers) put their secret at the end of the URL. Plotgres doesn't log it, but most proxies log full URLs. In nginx, turn off the access log for these requests, and copy the proxy lines from `location /`:

```nginx
location /api/incoming-events/ {
    access_log off;
    # The lines of location / go here too.
}
```

Plotgres still logs each of these requests with its time, status and client address. If Plotgres doesn't respond, nginx can still write the URL to its error log. To avoid that too, have the programs send the secret in the `Authorization` header.

## Applications in the cloud

An [AI application in the cloud](public-api.md#connect-by-signing-in) must be able to reach `/api/mcp`, `/api/oauth/token`, `/.well-known/oauth-protected-resource/api/mcp` and `/.well-known/oauth-authorization-server`. The rest of Plotgres can stay inside your network, because people open the sign-in page in their own browser. Many providers publish the IP ranges of their applications, so you can allow only those.

Some proxies handle `/.well-known/` themselves, for example for certificates. Make sure that yours forwards the two addresses above. If Plotgres is [below a path](#below-a-path), use the two from the table there instead.

## In a Node.js application

If Plotgres is [part of your application](node.md), the proxy is in front of that application. Forward the same addresses, and [set the trusted proxy](node.md#the-address-of-the-client) in Plotgres or in your framework.

## Check it

First, check the cookie. Sign in through the proxy with your own account. The request is JSON, so put a `\` before every `"` or `\` in the password. The command shows the attributes of the cookie without its value:

```sh
curl --silent --show-error --output /dev/null --dump-header - https://plotgres.example.com/api/session \
  --header 'Content-Type: application/json' --data @- <<'END' | grep -iE '^(HTTP|set-cookie)' | sed 's/session=[^;]*/session=.../'
{"email": "ada@example.com", "password": "..."}
END
```

The cookie must have the prefix `__Host-` and the attribute `Secure`:

```text
HTTP/2 200
set-cookie: __Host-plotgres_session=...; Path=/; Max-Age=2592000; HttpOnly; Secure; SameSite=Lax
```

If Plotgres is [below a path](#below-a-path), the prefix is `__Secure-`, and `Path` is that path.

If the prefix or `Secure` is missing, `PLOTGRES_PUBLIC_URL` still has an `http://` address, or the container was not recreated. If there is no cookie at all, signing in failed, and the first line shows the status.

Next, check that Plotgres sees the real addresses of visitors. Send a sign-in with a wrong password from another machine, not from the server:

```sh
curl https://plotgres.example.com/api/session \
  --header 'Content-Type: application/json' \
  --data '{"email": "nobody@example.com", "password": "wrong"}'
```

Then look at the log on the server. With `docker run`, use `docker logs plotgres 2>&1` instead of `docker compose logs plotgres`:

```sh
docker compose logs plotgres | grep api/session | tail -n 1
```

`client_ip` must be the address of the other machine, not of the proxy or a Docker network. If your server has IPv6, run the check twice, once with `--ipv4` added to `curl` and once with `--ipv6`.
