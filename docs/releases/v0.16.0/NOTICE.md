# guardy v0.16.0

The downstream adapter now uses toolsy v0.22.1 and prompty v0.18.0.
Toolsy rejects malformed JSON before calling the Guardy binder. Hosts
should handle SCHEMA_INVALID as a non-retryable tool error. They can no
longer rely on a Guardy PolicyFailure for malformed JSON through Toolsy.
Direct binder calls still preserve the JSON syntax error. Valid JSON with
a type mismatch still reaches Guardy for retryable correction.

Upgrade all used Guardy modules together. To restore the previous adapter
behavior, pin them to v0.15.0 and restore toolsy v0.20.9 and prompty
v0.17.3. Check the selected versions with go list -m all.
