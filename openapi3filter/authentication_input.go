package openapi3filter

import (
	"fmt"

	"github.com/getkin/kin-openapi/openapi3"
)

type AuthenticationInput struct {
	RequestValidationInput *RequestValidationInput
	SecuritySchemeName     string
	SecurityScheme         *openapi3.SecurityScheme
	Scopes                 []string
	onValid                func()
}

// OnValid registers fn to be called once every security scheme in the
// security requirement containing this scheme has been validated. For
// example, given:
//
//	security:
//	  - ClientId: []
//	    ClientSecret: []
//
// fn is called only if both ClientId and ClientSecret pass. Callbacks run
// in scheme-name order, after the request body has been restored. Calling
// OnValid again replaces the previously registered fn.
func (input *AuthenticationInput) OnValid(fn func()) {
	input.onValid = fn
}

func (input *AuthenticationInput) NewError(err error) error {
	if err == nil {
		if len(input.Scopes) == 0 {
			err = fmt.Errorf("security requirement %q failed", input.SecuritySchemeName)
		} else {
			err = fmt.Errorf("security requirement %q (scopes: %+v) failed", input.SecuritySchemeName, input.Scopes)
		}
	}
	return &RequestError{
		Input:  input.RequestValidationInput,
		Reason: "authorization failed",
		Err:    err,
	}
}
