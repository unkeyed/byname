The end-to-end tests drive a running Byname over HTTP. The stack needs an `ENCRYPTION_KEY` in `.env`:

```sh
grep -q ENCRYPTION_KEY .env 2>/dev/null || echo "ENCRYPTION_KEY=$(openssl rand -base64 32)" >> .env
docker compose up -d --build --wait
make e2e E2E_SETUP_TOKEN=<token from the setup link>
```
