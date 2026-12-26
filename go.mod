module github.com/getkin/kin-openapi

go 1.26

require (
	github.com/go-openapi/jsonpointer v0.22.5
	github.com/gorilla/mux v1.8.0
	github.com/santhosh-tekuri/jsonschema/v6 v6.0.3
	github.com/stretchr/testify v1.12.1
	go.yaml.in/yaml/v4 v4.0.0
)

require (
	github.com/go-openapi/swag/jsonname v0.25.5 // indirect
	go.yaml.in/yaml/v3 v3.0.5 // indirect
	golang.org/x/text v0.14.0 // indirect
)

replace go.yaml.in/yaml/v4 => github.com/oasdiff/go-yaml/v4 v4.0.0-20261226121022-27c70cbe980e
