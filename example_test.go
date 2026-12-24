package gofetch_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"time"

	"github.com/ruxwez/gofetch"
)

type exampleUser struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

func ExampleFetch_getJSON() {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":1,"name":"Ada"}`)
	}))
	defer srv.Close()

	res, err := gofetch.Fetch(srv.URL + "/users/1")
	if err != nil {
		fmt.Println("fetch:", err)
		return
	}
	defer res.Close()

	if !res.OK {
		fmt.Println("status:", res.Status, res.StatusText)
		return
	}
	user, err := res.JSON[exampleUser]()
	if err != nil {
		fmt.Println("decode:", err)
		return
	}
	fmt.Printf("%d %s: %s (#%d)\n", res.Status, res.StatusText, user.Name, user.ID)
	// Output:
	// 200 OK: Ada (#1)
}

func ExampleFetch_postJSON() {
	type reply struct {
		Method      string `json:"method"`
		ContentType string `json:"contentType"`
		Body        string `json:"body"`
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		fmt.Fprintf(w, `{"method":%q,"contentType":%q,"body":%q}`,
			r.Method, r.Header.Get("Content-Type"), body)
	}))
	defer srv.Close()

	res, err := gofetch.Fetch(srv.URL+"/users", gofetch.Init{
		Method: "POST",
		Body:   gofetch.JSON(map[string]string{"name": "Ada"}),
	})
	if err != nil {
		fmt.Println("fetch:", err)
		return
	}
	defer res.Close()

	got, err := res.JSON[reply]()
	if err != nil {
		fmt.Println("decode:", err)
		return
	}
	fmt.Printf("%d %s %s %s %s\n", res.Status, res.StatusText, got.Method, got.ContentType, got.Body)
	// Output:
	// 201 Created POST application/json {"name":"Ada"}
}

func ExampleNew() {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "%s %s", r.URL.Path, r.Header.Get("Authorization"))
	}))
	defer srv.Close()

	api := gofetch.New(gofetch.Config{
		BaseURL: srv.URL + "/v1",
		Headers: gofetch.Headers{"Authorization": "Bearer token"},
		Retries: 2,
	})
	res, err := api.Fetch("/users/1")
	if err != nil {
		fmt.Println("fetch:", err)
		return
	}
	text, err := res.Text()
	fmt.Println(text, err)
	// Output:
	// /v1/users/1 Bearer token <nil>
}

func ExampleInit_timeout() {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done() // never answers
	}))
	defer srv.Close()

	_, err := gofetch.Fetch(srv.URL, gofetch.Init{Timeout: 20 * time.Millisecond})
	fmt.Println(errors.Is(err, context.DeadlineExceeded))
	// Output:
	// true
}

func ExampleInit_maxBodyBytes() {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "a long response")
	}))
	defer srv.Close()

	res, err := gofetch.Fetch(srv.URL, gofetch.Init{MaxBodyBytes: 5})
	if err != nil {
		fmt.Println("fetch:", err)
		return
	}
	_, err = res.Text()
	fmt.Println(errors.Is(err, gofetch.ErrBodyTooLarge))
	// Output:
	// true
}

func ExampleFormData() {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, header, err := r.FormFile("file")
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		fmt.Fprintf(w, "%s: %s, %d bytes", r.FormValue("title"), header.Filename, header.Size)
	}))
	defer srv.Close()

	var form gofetch.FormData
	form.Append("title", "Notes")
	form.AppendFile("file", strings.NewReader("hello"), "notes.txt")

	res, err := gofetch.Fetch(srv.URL, gofetch.Init{Method: "POST", Body: form})
	if err != nil {
		fmt.Println("fetch:", err)
		return
	}
	text, err := res.Text()
	fmt.Println(text, err)
	// Output:
	// Notes: notes.txt, 5 bytes <nil>
}
