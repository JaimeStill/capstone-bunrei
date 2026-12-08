# Secrets

Bunrei's development-time secrets live in its committed, age-encrypted [`fnox.toml`](../fnox.toml),
following [development-time
secrets](https://github.com/standards-lab/architecture/blob/main/principles/development-secrets.md),
the one home for the convention: device keys, the offline backup, adding a device, rotating a
value, and supplying your own values in the gitignored `fnox.local.toml`. `mise secrets ls` lists
the secrets with their descriptions, and needs no key.

| Secret | Granted to | Use |
|--------|------------|-----|
| `AI_GATEWAY_TOKEN` | `serve`, `test:live` | The model gateway key issued to consumer `bunrei`, class `bulk`, which the service sends as the bearer token of every model request |

The file encrypts to two recipients, `laptop` and `backup`. Without a key that decrypts it, fnox
warns and leaves the variable unset, and the service sends no token, so the gateway refuses its
model requests. To get a key of your own, have one issued by ai-hosting's [key
procedure](https://github.com/standards-lab/ai-hosting/blob/main/docs/gateway.md#keys) for a
gateway you run, and set it in `fnox.local.toml` or export it. The integration tier needs no key:
its harness runs the service against a stand-in gateway with a token of its own.

The live tier needs the key. `mise run test:live` runs the `live`-tagged test in
[`integration/live_test.go`](../integration/live_test.go). The test loads the base `config.json`
and builds the service's pipelines node, with an in-memory cache in place of the PostgreSQL one.
Starting the node resolves `standard@v1`'s models against each alias's real model listing. The
test then embeds one short text through that pipeline and expects a vector of the profile's
configured dimensions. With `AI_GATEWAY_TOKEN` unset, it skips. A gateway that refuses the key fails the start, naming each
listing's status, such as `401 Unauthorized`. The check vets and lints the test under its tag
but never runs it, and no CI job runs it.

`mise run check` runs [`scripts/check/secrets.sh`](../scripts/check/secrets.sh), which reads the file
without a key and refuses a secret with no description, an age-provider value that is not age
ciphertext, an age recipient that is not post-quantum, a tracked file holding an age secret key, and
a `fnox.local.toml` or `.fnox.local.toml` that git doesn't ignore or that is tracked. It needs git,
jq, and the pinned yq.
