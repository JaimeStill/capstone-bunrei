# Secrets

Bunrei's development-time secrets live in its committed, age-encrypted [`fnox.toml`](../fnox.toml),
following [development-time
secrets](https://github.com/standards-lab/architecture/blob/main/principles/development-secrets.md),
the one home for the convention: device keys, the offline backup, adding a device, rotating a
value, and supplying your own values in the gitignored `fnox.local.toml`. `mise secrets ls` lists
the secrets with their descriptions, with no key.

| Secret | Granted to | Use |
|--------|------------|-----|
| `AI_GATEWAY_TOKEN` | `serve` | The model gateway key issued to consumer `bunrei`, class `bulk`, which the service sends as the bearer token of every model request |

The file encrypts to two recipients, `laptop` and `backup`. Without a key that decrypts it, fnox
warns and leaves the variable unset, and the service sends no token, so the gateway refuses its
model requests; an `AI_GATEWAY_TOKEN` you export yourself works the same. To get a key of your
own, have one issued by ai-hosting's [key
procedure](https://github.com/standards-lab/ai-hosting/blob/main/docs/gateway.md#keys) for a
gateway you run, and set it in `fnox.local.toml` or export it. The integration tier needs no key:
its harness runs the service against a stand-in gateway with a token of its own.

`mise run check` runs [`scripts/lint-secrets.sh`](../scripts/lint-secrets.sh), which reads the file
without a key and refuses a secret with no description, an age-provider value that is not age
ciphertext, a tracked file holding an age secret key, and a `fnox.local.toml` or
`.fnox.local.toml` that git doesn't ignore or that is tracked. It needs git, jq, and the pinned
yq.

