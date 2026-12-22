# Behind a reverse proxy

To let other people use Plotgres, put a reverse proxy in front of it. The proxy handles HTTPS. Plotgres itself speaks only plain HTTP.

## Two settings that matter

**`PLOTGRES_PUBLIC_URL`** is the address that people type, for example `https://plotgres.example.com`. Plotgres compares it with the origin that the browser sends, and so refuses requests that another site makes in the name of your users. If the proxy changes the `Host` header and this setting is missing, Plotgres can refuse its own page too, for example in an older browser.

**`PLOTGRES_TRUSTED_PROXIES`** is the address or network of the proxy. Behind a proxy, every request seems to come from the proxy. The address of the person is only in the `X-Forwarded-For` header, and anyone can write anything in that header. Plotgres therefore believes it only when the request comes from a proxy in this list.

- If you do not set it, all people share one address. Plotgres slows down an address after too many failed attempts to sign in, so one attacker can keep everybody out.
- If you set it too wide, for example `0.0.0.0/0`, an attacker can invent a new address for each attempt.

## Example with Caddy

[Caddy](https://caddyserver.com) gets and renews the certificate by itself. This example extends the [Compose installation](installation.md#with-a-new-postgresql). The name must point to your server, and ports 80 and 443 must be reachable from the internet.

Save this as `compose.override.yaml`, next to `compose.yaml`. Compose reads both files:

```yaml
services:
  plotgres:
    environment:
      PLOTGRES_PUBLIC_URL: https://plotgres.example.com
      PLOTGRES_TRUSTED_PROXIES: 172.30.0.0/24
    ports: !reset []

  caddy:
    image: caddy:2-alpine
    command: caddy reverse-proxy --from plotgres.example.com --to plotgres:8080
    ports: ["80:80", "443:443"]
    volumes: ["caddy:/data"]
    depends_on: [plotgres]
    restart: unless-stopped

networks:
  default:
    ipam:
      config: [{ subnet: 172.30.0.0/24 }]

volumes:
  caddy:
```

Replace `plotgres.example.com` in both places. Then stop the old containers, because their network changes, and start again:

```sh
docker compose down
docker compose up --detach --wait
```

- `ports: !reset []` removes the published port of Plotgres, so that nobody can go around the proxy. It needs Compose 2.24 or later.
- The fixed network makes the address of the proxy predictable. If `172.30.0.0/24` is in use on your machine, choose another private network, and change it in both places.

## Other proxies

Any reverse proxy works if it does two things:

- It serves Plotgres at the root of its own host name. A path such as `/plotgres` does not work.
- It adds the address of the client to `X-Forwarded-For`, or replaces the header.

For example, this is the part of an nginx configuration that forwards the requests:

```nginx
location / {
    proxy_pass http://127.0.0.1:8080;
    proxy_set_header Host $http_host;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
}
```

If nginx runs on the host and Plotgres in Docker, Plotgres does not see `127.0.0.1`. It sees the gateway of the Docker network. Find the address to trust in the `client_ip` of the log, as described below.

## Check it

Fail to sign in once, on purpose, through the proxy:

```sh
curl https://plotgres.example.com/api/session \
  --header 'Content-Type: application/json' \
  --data '{"email": "nobody@example.com", "password": "wrong"}'
docker compose logs plotgres | grep api/session
```

The last line of the log has a `client_ip`. It must be your address, not the address of the proxy. With Docker Desktop, or if you test from the same machine, it is the address of Docker's own gateway instead.
