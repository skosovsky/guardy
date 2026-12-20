# Declarative JSON checks

Run `go test -run TestAddressRuleByDialect -v .` to compare the schema alone
with `checkAddress` in email.go. The second pipeline requires a single `@`
and a nonempty part on each side, excluding ASCII whitespace. The example
compiles on demand. For a fixed schema, compile both pipelines once at setup.

On engine v6.0.3, Draft 4, 6 and 7 rejected two of three invalid examples.
They accepted `"@example.org"`. Default, 2019-09 and 2020-12 accepted all
three. Adding the application rule rejected all three in each configuration.
`"a@example.org"` passed both checks everywhere. This small fixture measures
the stated application rule only.

The input for the email rows is the JSON string `"bad"`. Actions are for the
default rule. Validation returns a report and a nil error. A construction
error leaves no validator or pipeline to run.

| Source | Dialect and constraint | Action | Error |
| --- | --- | --- | --- |
| Raw schema, no rule options | No `$schema`, default 2020-12, `format: email` | Pass | None |
| Raw schema, explicit `$schema` | Draft 4, 6 or 7, `format: email` | Retry | None |
| Raw schema, explicit `$schema` | 2019-09 or 2020-12, ordinary `format` annotation | Pass | None |
| Caller-supplied `$ref` resource | Draft 7 resource with `format: email` | Retry | None |
| Missing external `$ref` | Any supported dialect | No run | Compilation fails without fetching |
| Raw schema or `build.WithJSONSchema` | Default dialect, `pattern: "@"` | Retry | None |
| `build.CompileStringGuard` without schema option | No schema check, input `broken` | Pass with empty GuardSpec | None |
| Empty schema bytes, including nil in build | No document | No run | Decode error, build code `empty` |
| Schema `null` | Invalid schema | No run | Compilation error, build code `invalid_schema` |
| Schema `{}` | Default dialect, input `broken` or duplicate object keys | Retry | None |
| Schema `{}` | Default dialect, input `null` | Pass | None |

`NewJSONSchemaValidator` always requires a schema string. Omitting variadic
rule options keeps the defaults. `build.WithJSONSchema` takes the same raw
document as bytes. Invalid nonempty schemas produce a `ConfigurationError`
in build. A host that treats empty text, `{}` or `null` as absence must do
that before constructing the guard. For generated schemas, inspect the
generator's `$schema`. A struct field tagged with a format alone does not
make that format mandatory in ordinary Draft 2020-12.

Use an explicit assertion or a separate application rule when a format is
required. Even a dialect with format assertions need not enforce your
product's definition of a valid address.
