module github.com/skosovsky/guardy/examples/declarative_guard

go 1.27.5

require (
	github.com/skosovsky/guardy v0.15.0
	github.com/skosovsky/guardy/build v0.15.0
)

require (
	github.com/bahlo/generic-list-go v0.2.0 // indirect
	github.com/buger/jsonparser v1.7.0 // indirect
	github.com/invopop/jsonschema v0.14.0 // indirect
	github.com/pb33f/go-yaml v0.2.0 // indirect
	github.com/pb33f/ordered-map/v2 v2.3.2 // indirect
	github.com/santhosh-tekuri/jsonschema/v6 v6.0.3 // indirect
	github.com/skosovsky/guardy/ext/jsonschema v0.15.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/text v0.45.0 // indirect
)

replace (
	github.com/skosovsky/guardy => ../..
	github.com/skosovsky/guardy/build => ../../build
)

replace github.com/skosovsky/guardy/ext/jsonredact => ../../ext/jsonredact

replace github.com/skosovsky/guardy/ext/jsonschema => ../../ext/jsonschema
