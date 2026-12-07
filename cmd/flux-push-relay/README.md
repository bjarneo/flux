# Private Flux APNs relay

This optional HTTPS service accepts wake requests from **one authorized laptop**. It is not installed or started with Flux. The relay learns the device token, request time and sender address; Apple learns the app, destination, time and fixed alert: “Flux — Open Flux to reconnect.” Neither sees pending Flux content. The alert has no action buttons, identifiers or background command. Opening it returns the user to the ordinary paired connection. Acceptance by APNs is not proof of delivery, reconnection or approval.

## Provision on a trusted host

Build from the repository root using its `go.mod` toolchain:

```sh
go test ./internal/pushrelay ./cmd/flux-push-relay
go build -trimpath -o bin/flux-push-relay ./cmd/flux-push-relay
sudo install -m 0755 bin/flux-push-relay /usr/local/bin/flux-push-relay
sudo install -m 0644 dist/flux-push-relay.service /etc/systemd/system/flux-push-relay.service
sudo install -d -m 0700 /etc/flux-push-relay
```

Provision these root-owned files **outside the checkout**, using a private credential transfer method. Do not put secret values in shell arguments, source, an environment file or logs:

| `/etc/flux-push-relay/` file | Contents |
| --- | --- |
| `apns.p8` | Apple APNs token-signing key (P-256, PKCS#8 PEM). Restrict its topic and environment in Apple Developer where available. Keep this private key only on the relay host. |
| `bearer` | Independent, random secret for this laptop (e.g. 32 random bytes encoded as 64 hex characters, optional final newline). Write it directly to a private file; give only the opted-in laptop a private copy. Never use a phone token or an Apple credential as this secret. |
| `tls.key`, `tls-chain.pem` | Server certificate private key and matching PEM certificate chain. The certificate must be trusted by the laptop and valid for the configured relay hostname. Do not disable certificate verification. |
| `relay.conf` | Non-secret settings below. |

Use mode `0600` for these files. The example system unit uses `LoadCredential=` with a dynamic service account. For the bearer on a new installation, `sudo sh -c 'umask 077; openssl rand -hex 32 > /etc/flux-push-relay/bearer'` creates it without printing it; running that command again rotates it and requires reprovisioning the laptop.

Example `relay.conf` (set IDs to the signing key’s actual identifiers):

```ini
LISTEN=127.0.0.1:8443
APNS_ENVIRONMENT=sandbox
APNS_TEAM_ID=<10-character Apple developer team ID>
APNS_KEY_ID=<10-character APNs signing key ID>
```

Loopback works for a co-located laptop relay using a matching, trusted certificate. For a separate trusted host bind its **specific private interface IP** and a nonprivileged port; use a trusted DNS name for the laptop URL, restrict inbound access to the authorized laptop by network policy and allow outbound TCP 443 to Apple. A private network alone is not a substitute for bearer or TLS verification. No plaintext listener or outbound HTTP proxy is used. Do not enable HTTP/2 debug tracing, TLS interception, or request/header/body capture.

The fixed topic is `org.omarchy.flux.ios` (the app, not its share extension). `sandbox` sends only to `api.sandbox.push.apple.com` for a development-signed app. Use `production` only with the corresponding production entitlement and key; that setting uses only `api.push.apple.com`. There is no environment probing or fallback. Keep relay and laptop clocks accurate. After credentials and policy are in place, the operator can run `sudo systemctl daemon-reload` and `sudo systemctl enable --now flux-push-relay`.

In the laptop daemon's environment set `FLUX_PUSH_RELAY_URL` to the trusted HTTPS endpoint ending in `/v1/wake` and `FLUX_PUSH_RELAY_TOKEN_FILE` to the absolute path of its private bearer file (mode `0600`). Restart the daemon after changing either setting. Do not send an unsolicited test push; use the Go tests for the loopback HTTP/2 fixture instead.

## Request and responses

`POST /v1/wake` with `Content-Type: application/json`, `Authorization: Bearer …`, and a JSON object containing only `token` (nonempty even-length hex, up to 512 characters). No query string, topic, environment, content, expiry or command is accepted. Four simultaneous requests and twelve sends per sliding minute are allowed across the whole relay. The APNs alert uses a common collapse ID and two-minute expiration. The relay does not keep a recipient database or retry queue.

| Response | Meaning |
| --- | --- |
| `204` | APNs accepted the generic wake. |
| `410` | APNs rejected this registration as unregistered, invalid or for another topic. Drop only the matching registration; wait for one from the phone over paired TLS. Check the signing environment; never try the other Apple host automatically. |
| `429`, `503` | Concurrency/rate limit, APNs throttle, network, or provider/configuration failure. Retain the registration and back off (`Retry-After` in seconds). Repeated `503` also warrants checking clock, key, IDs, topic authorization and connectivity. |
| Other `4xx` | Invalid route/request/bearer. Correct configuration; do not discard phone registration. |

Responses are empty; raw provider diagnostics are not forwarded or logged. Rotate credentials by replacing the private files, updating the authorized laptop's bearer if needed, then restarting the service. To remove authorization, disable the laptop integration and rotate/delete the bearer, or stop and disable the relay. Revoke compromised APNs keys in Apple Developer as well. None of these operations alter Flux pairing or desktop permissions.
