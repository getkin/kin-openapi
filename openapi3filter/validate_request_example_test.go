package openapi3filter_test

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers/gorillamux"
)

func ExampleAuthenticationFunc() {
	const spec = `
openapi: 3.0.0
info:
  title: 'Validator'
  version: 0.0.1
components:
  securitySchemes:
    OAuth2:
      type: oauth2
      flows:
        clientCredentials:
          tokenUrl: /oauth2/token
          scopes:
            secrets.read: Ability to read secrets
            secrets.write: Ability to write secrets
paths:
  /secret:
    post:
      security:
        - OAuth2:
          - secrets.write
      responses:
        '200':
          description: Ok
        '401':
          description: Unauthorized
`
	var (
		errUnauthenticated = errors.New("login required")
		errForbidden       = errors.New("permission denied")
	)

	userScopes := map[string][]string{
		"Alice": {"secrets.read"},
		"Bob":   {"secrets.read", "secrets.write"},
	}

	authenticationFunc := func(_ context.Context, ai *openapi3filter.AuthenticationInput) error {
		user := ai.RequestValidationInput.Request.Header.Get("X-User")
		if user == "" {
			return errUnauthenticated
		}

		for _, requiredScope := range ai.Scopes {
			if slices.Contains(userScopes[user], requiredScope) {
				break
			} else {
				return errForbidden
			}
		}

		return nil
	}

	loader := openapi3.NewLoader()
	doc, _ := loader.LoadFromData([]byte(spec))
	router, _ := gorillamux.NewRouter(doc)

	validateRequest := func(req *http.Request) {
		route, pathParams, _ := router.FindRoute(req)

		validationInput := &openapi3filter.RequestValidationInput{
			Request:    req,
			PathParams: pathParams,
			Route:      route,
			Options: &openapi3filter.Options{
				AuthenticationFunc: authenticationFunc,
			},
		}
		err := openapi3filter.ValidateRequest(context.TODO(), validationInput)
		switch {
		case errors.Is(err, errUnauthenticated):
			fmt.Println("username is required")
		case errors.Is(err, errForbidden):
			fmt.Println("user is not allowed to perform this action")
		case err == nil:
			fmt.Println("ok")
		default:
			log.Fatal(err)
		}
	}

	req1, _ := http.NewRequest(http.MethodPost, "/secret", nil)
	req1.Header.Set("X-User", "Alice")

	req2, _ := http.NewRequest(http.MethodPost, "/secret", nil)
	req2.Header.Set("X-User", "Bob")

	req3, _ := http.NewRequest(http.MethodPost, "/secret", nil)

	validateRequest(req1)
	validateRequest(req2)
	validateRequest(req3)
	// output:
	// user is not allowed to perform this action
	// ok
	// username is required
}

func ExampleAuthenticationInput_OnValid() {
	const spec = `
openapi: 3.0.0
info:
  title: "Validator"
  version: 0.0.1
components:
  securitySchemes:
    ClientID:
      type: apiKey
      in: header
      name: X-Client-ID
    ClientSecret:
      type: apiKey
      in: header
      name: X-Client-Secret

paths:
  /secret:
    post:
      security:
        - ClientID: []
          ClientSecret: []
      responses:
        "200":
          description: Ok
        "401":
          description: Unauthorized
`

	type (
		clientCredentialsKey struct{}
		clientCredentials    struct {
			ClientID     string
			ClientSecret string
		}
	)
	errForbidden := errors.New("permission denied")

	authenticationFunc := func(ctx context.Context, ai *openapi3filter.AuthenticationInput) error {
		value := ai.RequestValidationInput.Request.Header.Get(ai.SecurityScheme.Name)
		cc := ctx.Value(clientCredentialsKey{}).(*clientCredentials)
		switch ai.SecuritySchemeName {
		case "ClientID":
			ai.OnValid(func() {
				cc.ClientID = value
			})
		case "ClientSecret":
			ai.OnValid(func() {
				cc.ClientSecret = value
			})
		default:
			return fmt.Errorf("%w: %s", errors.ErrUnsupported, ai.SecuritySchemeName)
		}

		if value == "" {
			return errForbidden
		}

		return nil
	}

	loader := openapi3.NewLoader()
	doc, err := loader.LoadFromData([]byte(spec))
	if err != nil {
		log.Fatal(err)
	}
	router, _ := gorillamux.NewRouter(doc)

	validateRequest := func(req *http.Request) {
		route, pathParams, _ := router.FindRoute(req)

		validationInput := &openapi3filter.RequestValidationInput{
			Request:    req,
			PathParams: pathParams,
			Route:      route,
			Options: &openapi3filter.Options{
				AuthenticationFunc: authenticationFunc,
			},
		}
		err := openapi3filter.ValidateRequest(req.Context(), validationInput)
		switch {
		case errors.Is(err, errForbidden):
			fmt.Println("empty or missing token")
			fmt.Println(req.Context().Value(clientCredentialsKey{}).(*clientCredentials))
		case err == nil:
			fmt.Println("ok")
			fmt.Println(req.Context().Value(clientCredentialsKey{}).(*clientCredentials))
		default:
			log.Fatal(err)
		}
	}

	ctx1 := context.WithValue(context.Background(), clientCredentialsKey{}, new(clientCredentials))
	req1, _ := http.NewRequestWithContext(ctx1, http.MethodPost, "/secret", nil)
	req1.Header.Set("X-Client-ID", "id")

	ctx2 := context.WithValue(context.Background(), clientCredentialsKey{}, new(clientCredentials))
	req2, _ := http.NewRequestWithContext(ctx2, http.MethodPost, "/secret", nil)
	req2.Header.Set("X-Client-Secret", "secret")

	ctx3 := context.WithValue(context.Background(), clientCredentialsKey{}, new(clientCredentials))
	req3, _ := http.NewRequestWithContext(ctx3, http.MethodPost, "/secret", nil)
	req3.Header.Set("X-Client-ID", "id")
	req3.Header.Set("X-Client-Secret", "secret")

	validateRequest(req1)
	validateRequest(req2)
	validateRequest(req3)

	// Output:
	// empty or missing token
	// &{ }
	// empty or missing token
	// &{ }
	// ok
	// &{id secret}
}
