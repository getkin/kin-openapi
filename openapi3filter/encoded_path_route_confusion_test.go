package openapi3filter_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers/gorillamux"
	legacyrouter "github.com/getkin/kin-openapi/routers/legacy"
)

func TestEncodedPathAuthorizationBypass(t *testing.T) {
	t.Parallel()

	var authCalls atomic.Int64
	var downstreamRoute atomic.Value
	var protectedID atomic.Value

	handler := &openapi3filter.ValidationHandler{
		File: "testdata/encoded_path_authorization_bypass.yml",
		AuthenticationFunc: func(_ context.Context, input *openapi3filter.AuthenticationInput) error {
			authCalls.Add(1)
			if input.RequestValidationInput.Request.Header.Get("X-API-Key") != "good" {
				return input.NewError(errors.New("missing or invalid X-API-Key"))
			}
			return nil
		},
		ErrorEncoder: func(_ context.Context, _ error, w http.ResponseWriter) {
			w.WriteHeader(http.StatusUnauthorized)
		},
	}
	err := handler.Load()
	require.NoError(t, err)

	downstream := mux.NewRouter().UseEncodedPath()
	downstream.HandleFunc("/public/status", func(w http.ResponseWriter, _ *http.Request) {
		downstreamRoute.Store("/public/status")
		w.WriteHeader(http.StatusNoContent)
	}).Methods(http.MethodGet)
	downstream.HandleFunc("/{id}", func(w http.ResponseWriter, r *http.Request) {
		downstreamRoute.Store("/{id}")
		protectedID.Store(mux.Vars(r)["id"])
		w.WriteHeader(http.StatusAccepted)
	}).Methods(http.MethodGet)

	server := httptest.NewServer(handler.Middleware(downstream))
	defer server.Close()

	request := func(path string) int {
		t.Helper()
		response, err := server.Client().Get(server.URL + path)
		require.NoError(t, err)
		defer response.Body.Close()
		return response.StatusCode
	}

	t.Run("canonical protected route is rejected", func(t *testing.T) {
		before := authCalls.Load()
		status := request("/ordinary")
		require.Equal(t, http.StatusUnauthorized, status)
		require.Equal(t, before+1, authCalls.Load())
	})

	t.Run("canonical public route reaches public handler", func(t *testing.T) {
		before := authCalls.Load()
		status := request("/public/status")
		require.Equal(t, http.StatusNoContent, status)
		route, _ := downstreamRoute.Load().(string)
		require.Equal(t, "/public/status", route)
		require.Equal(t, before, authCalls.Load())
	})

	t.Run("encoded slash skips authentication and reaches protected handler", func(t *testing.T) {
		before := authCalls.Load()
		status := request("/public%2Fstatus")
		require.Equal(t, http.StatusUnauthorized, status)
		route, _ := downstreamRoute.Load().(string)
		require.Equal(t, "/public/status", route)
		id, _ := protectedID.Load().(string)
		require.Equal(t, "", id)
		require.Equal(t, before, authCalls.Load())
	})

	t.Run("documented Router.Use wiring has the same bypass", func(t *testing.T) {
		var useAuthCalls atomic.Int64
		var useRoute atomic.Value
		var useProtectedID atomic.Value
		useHandler := &openapi3filter.ValidationHandler{
			File: "testdata/encoded_path_authorization_bypass.yml",
			AuthenticationFunc: func(_ context.Context, input *openapi3filter.AuthenticationInput) error {
				useAuthCalls.Add(1)
				return input.NewError(errors.New("missing or invalid X-API-Key"))
			},
			ErrorEncoder: func(_ context.Context, _ error, w http.ResponseWriter) {
				w.WriteHeader(http.StatusUnauthorized)
			},
		}
		err := useHandler.Load()
		require.NoError(t, err)

		useRouter := mux.NewRouter().UseEncodedPath()
		useRouter.HandleFunc("/public/status", func(w http.ResponseWriter, _ *http.Request) {
			useRoute.Store("/public/status")
			w.WriteHeader(http.StatusNoContent)
		}).Methods(http.MethodGet)
		useRouter.HandleFunc("/{id}", func(w http.ResponseWriter, r *http.Request) {
			useRoute.Store("/{id}")
			useProtectedID.Store(mux.Vars(r)["id"])
			w.WriteHeader(http.StatusAccepted)
		}).Methods(http.MethodGet)
		useRouter.Use(useHandler.Middleware)

		useServer := httptest.NewServer(useRouter)
		defer useServer.Close()
		response, err := useServer.Client().Get(useServer.URL + "/public%2Fstatus")
		require.NoError(t, err)
		defer response.Body.Close()

		require.Equal(t, http.StatusUnauthorized, response.StatusCode)
		route, _ := useRoute.Load().(string)
		require.Equal(t, "", route)
		id, _ := useProtectedID.Load().(string)
		require.Equal(t, "", id)
		require.Equal(t, int64(0), useAuthCalls.Load())
	})
}

type encodedPathFixture struct {
	authCalls atomic.Int64
	served    atomic.Value
}

func (f *encodedPathFixture) authenticate(_ context.Context, input *openapi3filter.AuthenticationInput) error {
	f.authCalls.Add(1)
	if input.RequestValidationInput.Request.Header.Get("X-API-Key") != "good" {
		return input.NewError(errors.New("missing or invalid X-API-Key"))
	}
	return nil
}

func (f *encodedPathFixture) handle(router *mux.Router, path string, status int) {
	router.HandleFunc(path, func(w http.ResponseWriter, _ *http.Request) {
		f.served.Store(path)
		w.WriteHeader(status)
	}).Methods(http.MethodGet)
}

func (f *encodedPathFixture) get(t *testing.T, server *httptest.Server, path, apiKey string) (int, string) {
	t.Helper()
	f.served.Store("")
	request, err := http.NewRequest(http.MethodGet, server.URL+path, nil)
	require.NoError(t, err)
	if apiKey != "" {
		request.Header.Set("X-API-Key", apiKey)
	}
	response, err := server.Client().Do(request)
	require.NoError(t, err)
	defer response.Body.Close()
	served, _ := f.served.Load().(string)
	return response.StatusCode, served
}

func loadEncodedPathDoc(t *testing.T, file string) *openapi3.T {
	t.Helper()
	loader := openapi3.NewLoader()
	doc, err := loader.LoadFromFile(file)
	require.NoError(t, err)
	require.NoError(t, doc.Validate(loader.Context))
	return doc
}

func TestEncodedCharacterAuthorizationBypass(t *testing.T) {
	t.Parallel()

	var f encodedPathFixture
	handler := &openapi3filter.ValidationHandler{
		File:               "testdata/encoded_path_authorization_bypass.yml",
		AuthenticationFunc: f.authenticate,
		ErrorEncoder: func(_ context.Context, _ error, w http.ResponseWriter) {
			w.WriteHeader(http.StatusUnauthorized)
		},
	}
	require.NoError(t, handler.Load())

	downstream := mux.NewRouter().UseEncodedPath()
	f.handle(downstream, "/public/status", http.StatusNoContent)
	f.handle(downstream, "/public/{name}", http.StatusAccepted)
	f.handle(downstream, "/{id}", http.StatusAccepted)
	server := httptest.NewServer(handler.Middleware(downstream))
	defer server.Close()

	for _, path := range []string{"/public/st%61tus", "/public/%73tatus"} {
		t.Run(path, func(t *testing.T) {
			before := f.authCalls.Load()
			status, served := f.get(t, server, path, "")
			require.Equal(t, http.StatusUnauthorized, status)
			require.Equal(t, "", served)
			require.Equal(t, before, f.authCalls.Load())
		})
	}

	t.Run("encoded characters inside a parameter still reach the protected handler", func(t *testing.T) {
		status, served := f.get(t, server, "/public/a%20b", "good")
		require.Equal(t, http.StatusAccepted, status)
		require.Equal(t, "/public/{name}", served)
	})
}

func TestValidatorMiddlewareEncodedPathAuthorizationBypass(t *testing.T) {
	t.Parallel()

	t.Run("legacy router and a router matching the escaped path", func(t *testing.T) {
		var f encodedPathFixture
		router, err := legacyrouter.NewRouter(loadEncodedPathDoc(t, "testdata/encoded_path_authorization_bypass.yml"))
		require.NoError(t, err)
		validator := openapi3filter.NewValidator(router,
			openapi3filter.ValidationOptions(openapi3filter.Options{AuthenticationFunc: f.authenticate}),
			openapi3filter.OnErr(func(_ context.Context, w http.ResponseWriter, status int, _ openapi3filter.ErrCode, _ error) {
				w.WriteHeader(status)
			}),
		)

		downstream := mux.NewRouter().UseEncodedPath()
		f.handle(downstream, "/public/status", http.StatusNoContent)
		f.handle(downstream, "/{id}", http.StatusAccepted)
		server := httptest.NewServer(validator.Middleware(downstream))
		defer server.Close()

		status, served := f.get(t, server, "/public/status", "")
		require.Equal(t, http.StatusNoContent, status)
		require.Equal(t, "/public/status", served)

		status, served = f.get(t, server, "/public%2Fstatus", "")
		require.Equal(t, http.StatusNotFound, status)
		require.Equal(t, "", served)
		require.Equal(t, int64(0), f.authCalls.Load())
	})

	t.Run("gorillamux router and a router matching the decoded path", func(t *testing.T) {
		var f encodedPathFixture
		router, err := gorillamux.NewRouter(loadEncodedPathDoc(t, "testdata/encoded_path_server_authorization_bypass.yml"))
		require.NoError(t, err)
		validator := openapi3filter.NewValidator(router,
			openapi3filter.ValidationOptions(openapi3filter.Options{AuthenticationFunc: f.authenticate}),
			openapi3filter.OnErr(func(_ context.Context, w http.ResponseWriter, status int, _ openapi3filter.ErrCode, _ error) {
				w.WriteHeader(status)
			}),
		)

		downstream := mux.NewRouter()
		f.handle(downstream, "/api/files/secret/data", http.StatusAccepted)
		f.handle(downstream, "/api/files/{name}", http.StatusNoContent)
		server := httptest.NewServer(validator.Middleware(downstream))
		defer server.Close()

		status, served := f.get(t, server, "/api/files/secret%2Fdata", "")
		require.Equal(t, http.StatusNotFound, status)
		require.Equal(t, "", served)
		require.Equal(t, int64(0), f.authCalls.Load())

		status, _ = f.get(t, server, "/api/files/secret/data", "")
		require.Equal(t, http.StatusBadRequest, status)
		require.Equal(t, int64(1), f.authCalls.Load())
	})

	t.Run("an encoded slash inside a path parameter is still accepted", func(t *testing.T) {
		router, err := gorillamux.NewRouter(loadEncodedPathDoc(t, "testdata/encoded_path_server_authorization_bypass.yml"))
		require.NoError(t, err)
		validator := openapi3filter.NewValidator(router)

		var served atomic.Value
		server := httptest.NewServer(validator.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			served.Store(r.URL.EscapedPath())
			w.WriteHeader(http.StatusNoContent)
		})))
		defer server.Close()

		response, err := server.Client().Get(server.URL + "/api/files/a%2Fb")
		require.NoError(t, err)
		defer response.Body.Close()
		require.Equal(t, http.StatusNoContent, response.StatusCode)
		require.Equal(t, "/api/files/a%2Fb", served.Load())
	})
}

func TestServerURLEncodedPathAuthorizationBypass(t *testing.T) {
	t.Parallel()

	var f encodedPathFixture
	handler := &openapi3filter.ValidationHandler{
		File:               "testdata/encoded_path_server_authorization_bypass.yml",
		AuthenticationFunc: f.authenticate,
		ErrorEncoder: func(_ context.Context, _ error, w http.ResponseWriter) {
			w.WriteHeader(http.StatusUnauthorized)
		},
	}
	require.NoError(t, handler.Load())

	downstream := mux.NewRouter()
	f.handle(downstream, "/api/files/secret/data", http.StatusAccepted)
	f.handle(downstream, "/api/files/{name}", http.StatusNoContent)
	server := httptest.NewServer(handler.Middleware(downstream))
	defer server.Close()

	status, served := f.get(t, server, "/api/files/readme", "")
	require.Equal(t, http.StatusNoContent, status)
	require.Equal(t, "/api/files/{name}", served)

	status, served = f.get(t, server, "/api/files/secret%2Fdata", "")
	require.Equal(t, http.StatusUnauthorized, status)
	require.Equal(t, "", served)

	status, served = f.get(t, server, "/api/files/secret%2Fdata", "good")
	require.Equal(t, http.StatusUnauthorized, status)
	require.Equal(t, "", served)
}
