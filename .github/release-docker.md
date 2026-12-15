
## Run it with Docker

The image supports linux/amd64 and linux/arm64. Export the PostgreSQL connection
URLs in your shell. Use the database owner for `MIGRATION_DATABASE_URL`, the
records runtime role for `DATABASE_URL`, and the identity runtime role for
`AUTH_DATABASE_URL`.

Check and apply migrations before starting the server.

```sh
image=ghcr.io/@REPOSITORY@:@VERSION@
docker run --rm -e MIGRATION_DATABASE_URL "$image" migrate status
docker run --rm -e MIGRATION_DATABASE_URL "$image" migrate up
```

Place your certificate chain in `tls/tls.crt` and its private key in
`tls/tls.key`. Grant the container's nonroot user read access to both files.
Start the HTTPS server with the bundled web assets. Set `--public-url` to the
origin your users open. Arguments after the image replace the image's default
command as a whole, so repeat the TLS and asset flags.

```sh
docker run -d --name salescompel -p 8443:8443 \
  --mount "type=bind,src=$PWD/tls,dst=/etc/salescompel/tls,readonly" \
  -e DATABASE_URL -e AUTH_DATABASE_URL "$image" \
  serve --addr :8443 --public-url https://crm.example.com \
  --tls-cert /etc/salescompel/tls/tls.crt --tls-key /etc/salescompel/tls/tls.key \
  --assets /usr/share/salescompel/web
```

Sign-in and token requests are throttled by client address. If a reverse
proxy or load balancer stands in front of the container, the server sees only
that proxy's address: all clients then share one throttle, and a few junk
requests per second keep everyone from signing in. Add `--trusted-proxy` with
the proxy's address range (repeatable), for example
`--trusted-proxy 10.0.0.5/32`. The server then takes the client's address from
the proxy's `X-Forwarded-For` header. The range must hold only your proxies,
never clients. Without the flag the server logs one line when a request
carries that header. See the
[operator guide](https://github.com/@REPOSITORY@/blob/@TAG@/docs/compat/plan-48-security-review.md#operator-guide).

For database setup, the metadata worker, upgrades and a production checklist, see
[Deployment](https://github.com/@REPOSITORY@/blob/@TAG@/docs/deployment.md).
