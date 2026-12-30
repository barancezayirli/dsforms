# Deployment

## Docker image

Pre-built images are published to GitHub Container Registry on every release.

```yaml
services:
  dsforms:
    image: ghcr.io/barancezayirli/formward:latest
    restart: unless-stopped
    ports:
      - "8080:8080"
    volumes:
      - dsforms_data:/data
    environment:
      - SECRET_KEY=your-secret-key
      - BASE_URL=https://forms.yourdomain.com
      - SMTP_HOST=smtp.example.com
      - SMTP_PORT=587
      - SMTP_USER=you@example.com
      - SMTP_PASS=your-password
      - SMTP_FROM=Formward <noreply@example.com>

volumes:
  dsforms_data:
```

`latest` follows every release. To stay on one version, write its number in place
of `latest`, as listed on the
[releases page](https://github.com/barancezayirli/formward/releases). Versions
1.1.1 to 1.3.0 never had an image.

Every release is also published as `ghcr.io/barancezayirli/dsforms`, the name it
had before. Coming from DSForms? Read [Upgrading to Formward](upgrading.md).

Everything lives in the `/data` volume as a single SQLite file. Back that up and
you have backed up the whole instance.

## Reverse proxy

Put Formward behind a proxy for TLS.

**Nginx**

```nginx
server {
    listen 443 ssl;
    server_name forms.example.com;

    ssl_certificate     /etc/letsencrypt/live/forms.example.com/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/forms.example.com/privkey.pem;

    client_max_body_size 100m;

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }

    location /admin/backups/import {
        client_max_body_size 0;
        proxy_request_buffering off;
        proxy_pass http://127.0.0.1:8080;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }

    location /mcp {
        proxy_pass http://127.0.0.1:8080;
        proxy_set_header Host $proxy_host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }
}
```

`client_max_body_size` is needed: without it nginx refuses everything over 1 MB,
so a backup can't be restored from its page, and a form that is sent with files
does not arrive. Formward has its own limits, and none is higher, but for a
restore: a backup may have any size for which the disk has room, so its path has
`client_max_body_size 0`, which switches nginx's check off. Without that, a
backup over 100 MB is refused by nginx. `proxy_request_buffering off` has nginx
pass it on as it arrives instead of keeping a copy of its own first.
(nginx's own documentation:
[client_max_body_size](https://nginx.org/en/docs/http/ngx_http_core_module.html#client_max_body_size),
[proxy_request_buffering](https://nginx.org/en/docs/http/ngx_http_proxy_module.html#proxy_request_buffering).)

**Caddy**

```
forms.example.com {
    reverse_proxy /mcp localhost:8080 {
        header_up Host {upstream_hostport}
    }
    reverse_proxy localhost:8080
}
```

`/mcp` has its own lines because of one check: a request that reaches the app on
the same computer (`127.0.0.1`) with another host name is answered 403 there.
So for `/mcp` the proxy sends the app's own address as the host name.

Set `BASE_URL=https://forms.example.com` so session cookies get the `Secure`
flag. A `/` at its end, right after the host, does no harm: it is left out.

> **If you use IP or CIDR filter rules, the proxy is part of your security
> boundary.** Formward trusts `X-Forwarded-For` for the client IP, so anything
> that can reach it directly can set that header to whatever it likes. Bind
> Formward to localhost, as above, so only the proxy can reach it. Email and
> domain rules are unaffected — those match the sender field, which is validated
> rather than taken from a header.

## Health checks

`GET /healthz` returns `200 ok` when the process can reach its database, and
`503 database unavailable` when it cannot. It runs a real query rather than
checking that the server is listening — the failure worth catching is a process
that is up and answering every request with an error, which only a restart
fixes. While the server is stopping it refuses new connections; only a request
on a connection that is already open gets `503 stopping`. See
[Stopping and restarting](operations.md#stopping-and-restarting).

The Docker image ships a `HEALTHCHECK` that uses it, so `docker ps` reports
health and orchestrators restart the container on their own. Nothing needs
configuring.

It deliberately does not verify database *integrity*. A corrupt database is not
something a restart repairs, and failing a liveness probe on it turns a
damaged-but-serving instance into a crash loop.

What it does and does not catch: it catches a database that no longer answers. It
does not catch the file being deleted out
from under a running process, because SQLite keeps the open inode and queries
keep succeeding against a file that no longer has a name.
