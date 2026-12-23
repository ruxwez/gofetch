package gofetch_test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"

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
