# Hook Dispatch

A local Go webhook delivery service with HMAC signatures, bounded retries, and delivery status tracking.
JSON events are queued and delivered to a single configured endpoint.

## Requirements

- Go 1.22 or later.
- Python 3 to run the included example receiver.

The service uses only the Go standard library.

## Quick start

Start the example receiver in one terminal:

```bash
export WEBHOOK_SECRET='local-development-secret-change-me'
python3 receiver.py
```

Start Hook Dispatch in another terminal:

```bash
export WEBHOOK_SECRET='local-development-secret-change-me'
export API_TOKEN='local-api-token-change-me'
export WEBHOOK_TARGET='http://127.0.0.1:9090/events'
go run .
```

Submit an event:

```bash
export API_TOKEN='local-api-token-change-me'
curl -sS -X POST http://127.0.0.1:8080/deliveries \
  -H "Authorization: Bearer $API_TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"type":"order.created","orderId":"A-101"}'
```

The service returns HTTP `202` with a delivery ID. Use that ID to inspect its status:

```bash
curl -sS 'http://127.0.0.1:8080/deliveries?id=DELIVERY_ID' \
  -H "Authorization: Bearer $API_TOKEN"
```

The receiver prints `Verified delivery` after checking the signature.

## Configuration

| Variable | Description | Default |
|---|---|---|
| `WEBHOOK_TARGET` | HTTP or HTTPS destination without embedded credentials. | Required |
| `WEBHOOK_SECRET` | HMAC signing secret, at least 16 characters. | Required |
| `API_TOKEN` | Bearer token for the delivery API, at least 16 characters. | Required |
| `LISTEN_ADDR` | HTTP listening address. | `127.0.0.1:8080` |

Example credentials are for development. Configure your own token and secret.

## Delivery behavior

- States: `queued`, `sending`, `retrying`, `delivered`, and `failed`.
- A `2xx` response completes delivery.
- Network errors, HTTP `429`, and `5xx` responses are retried.
- At most four attempts, with delays of 1, 2, and 4 seconds.
- Each attempt has a 10-second timeout. Redirects are not followed.
- `X-Delivery-ID` remains the same across retries.
- `X-Webhook-Signature` contains `sha256=` followed by the hex-encoded
  HMAC-SHA256 of the raw request body.

Consumers should deduplicate by delivery ID. Delivery is not exactly-once.

## API limits

Requests require `Authorization: Bearer TOKEN`. Invalid credentials return `401`.
The maximum JSON payload is 64 KiB. The pending queue holds 100 deliveries;
history holds up to 10,000 entries. Capacity exhaustion returns `503`.

## Storage and concurrency

The queue and delivery history are stored in memory and reset when the process
restarts. One worker handles deliveries sequentially. Persistent storage, manual
replay, replay protection, and `Retry-After` scheduling are not implemented.

## Tests

```bash
gofmt -w main.go main_test.go
go test -race ./...
```

## Docker

With the receiver running on your Docker Desktop host:

```bash
docker build -t hook-dispatch .
docker run --rm -p 127.0.0.1:8080:8080 \
  -e API_TOKEN -e WEBHOOK_SECRET \
  -e WEBHOOK_TARGET=http://host.docker.internal:9090/events \
  hook-dispatch
```

The image listens on `0.0.0.0:8080` inside the container. On Linux, configure
host access explicitly or use a receiver on the same container network.

## License

MIT. See [LICENSE](LICENSE).
