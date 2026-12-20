module github.com/skosovsky/guardy/ext/jsonschema

go 1.27.5

require (
	github.com/invopop/jsonschema v0.14.0
	github.com/santhosh-tekuri/jsonschema/v6 v6.0.3
	github.com/skosovsky/guardy v0.11.1
)

require (
	github.com/bahlo/generic-list-go v0.2.0 // indirect
	github.com/buger/jsonparser v1.7.0 // indirect
	github.com/dlclark/regexp2 v1.12.0 // indirect
	github.com/pb33f/go-yaml v0.2.0 // indirect
	github.com/pb33f/ordered-map/v2 v2.3.2 // indirect
	github.com/stretchr/testify v1.12.1 // indirect
	go.yaml.in/yaml/v3 v3.0.6 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/text v0.45.0 // indirect
)

replace github.com/skosovsky/guardy => ../..

replace github.com/skosovsky/guardy/ext/jsonredact => ../jsonredact
