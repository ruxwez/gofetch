# gofetch

Librería pequeña de Go con una API parecida a `fetch` de JavaScript sobre `net/http`. Sin dependencias externas.

El comportamiento (redirecciones, gzip transparente, pooling de conexiones) es el de `net/http`, no el de un navegador: no hay CORS, cookies de navegador, CSP ni nada propio del entorno web.

Requiere **Go 1.27** o superior (usa métodos genéricos, como `res.JSON[User]()`).

## Instalación

```sh
go get github.com/ruxwez/gofetch
```

Para probar los últimos cambios antes de que salgan en una versión (rama `nightly`, puede ser inestable):

```sh
go get github.com/ruxwez/gofetch@nightly
```

## GET con JSON

```go
type User struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

res, err := gofetch.Fetch("https://api.example.com/users/1")
if err != nil {
	return fmt.Errorf("fetch: %w", err)
}
defer res.Close()

if !res.OK {
	return fmt.Errorf("respuesta inesperada: %d %s", res.Status, res.StatusText)
}

user, err := res.JSON[User]()
if err != nil {
	return fmt.Errorf("decode: %w", err)
}
fmt.Println(user.Name)
```

`JSON`, `Text` y `Bytes` leen todo el cuerpo y lo cierran; por eso el `defer res.Close()` es inocuo después de llamarlos.

## POST con JSON

```go
res, err := gofetch.Fetch("https://api.example.com/users", gofetch.Init{
	Method: "POST",
	Body:   gofetch.JSON(User{Name: "Ada"}),
})
if err != nil {
	return err
}
defer res.Close()
```

`Init` es opcional y se admite como máximo uno por llamada. `Method` vacío significa `GET`; cualquier otro valor se pasa a mayúsculas.

## Timeout y cancelación

**Por defecto no hay timeout**: si el servidor no contesta, `Fetch` puede esperar para siempre. Para ponerle un límite a una petición usa `Timeout`:

```go
res, err := gofetch.Fetch("https://api.example.com/lento", gofetch.Init{
	Timeout: 5 * time.Second,
})
```

`Timeout` es opcional y cubre la petición entera, incluidas las redirecciones y la lectura del cuerpo. Si lo indicas, sustituye en esa petición al `Timeout` del `http.Client`; si es cero, se respeta el del cliente. Un valor negativo es un error.

Para cancelar desde fuera, o compartir un plazo entre varias operaciones, usa `Signal`:

```go
ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
defer cancel()

res, err := gofetch.Fetch("https://api.example.com/lento", gofetch.Init{Signal: ctx})
if err != nil {
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("timeout: %w", err)
	}
	return err
}
defer res.Close()
```

`Signal` es un `context.Context`; si es `nil` se usa `context.Background()`. Se puede combinar con `Timeout`: gana el que venza primero. En ambos casos `errors.Is(err, context.DeadlineExceeded)` detecta el timeout.

## Cliente propio

```go
client := gofetch.New(gofetch.Config{
	HTTPClient: &http.Client{Timeout: 10 * time.Second},
})

res, err := client.Fetch("https://api.example.com/users/1")
```

`Config.HTTPClient` nil usa `http.DefaultClient`. El valor cero de `Client` (`var c gofetch.Client`) también funciona y es seguro de usar concurrentemente. `gofetch.Fetch` usa un cliente por defecto del paquete.

### URL base

Con `BaseURL` creas un cliente que apunta a una API y luego pasas solo los paths:

```go
api := gofetch.New(gofetch.Config{BaseURL: "https://api.example.com/v1"})

res, err := api.Fetch("/users/1") // https://api.example.com/v1/users/1
```

- La base y el path se unen con una sola `/`, así que `users/1` y `/users/1` dan lo mismo. El path de la base (`/v1`) siempre se conserva.
- También puedes añadir la query: `api.Fetch("/users?page=2")`.
- Una URL completa, como `https://otro.example.com/x`, se usa tal cual e ignora la base. Por eso no pases a `Fetch` texto de usuarios sin validar: podrían elegir el host. Para meter un valor en el path usa `url.PathEscape`.
- `BaseURL` debe ser una URL absoluta sin query ni fragmento; si no lo es, `Fetch` devuelve un error.

### Límite de tamaño de la respuesta

`Text`, `Bytes` y `JSON` cargan el cuerpo entero en memoria. Con servidores en los que no confías puedes limitarlo con `MaxBodyBytes`:

```go
res, err := gofetch.Fetch("https://api.example.com/users", gofetch.Init{
	MaxBodyBytes: 10 << 20, // 10 MiB
})
if err != nil {
	return err
}
users, err := res.JSON[[]User]()
if errors.Is(err, gofetch.ErrBodyTooLarge) {
	// la respuesta supera el límite
}
```

Es opcional y por defecto no hay límite. Cuenta los bytes ya descomprimidos y no afecta a quien lee `res.Body` directamente.

Para aplicar el mismo límite a todas las peticiones de un cliente, ponlo en `Config`:

```go
client := gofetch.New(gofetch.Config{MaxBodyBytes: 10 << 20})
```

El valor de `Init` manda sobre el de `Config`: cero usa el del cliente y un valor negativo quita el límite en esa petición.

## Cabeceras y Host

```go
res, err := gofetch.Fetch(endpoint, gofetch.Init{
	Headers: gofetch.Headers{
		"Accept": "application/json",
		"Host":   "api.internal", // se aplica a req.Host, no como cabecera normal
	},
})
```

Los nombres se comparan sin distinguir mayúsculas. El mapa del llamador nunca se modifica. Un `Content-Type` en `Headers` (con cualquier capitalización) tiene prioridad sobre el inferido.

Cada cabecera se envía una sola vez. Para mandar varios valores, júntalos en el mismo texto: con comas en las cabeceras que admiten listas, como `Accept`, y con punto y coma en `Cookie`:

```go
gofetch.Headers{
	"Accept": "application/json, text/plain",
	"Cookie": "a=1; b=2",
}
```

En HTTP, una lista separada por comas equivale a repetir la cabecera. Enviar la misma cabecera en líneas separadas no está soportado. Las de la respuesta sí conservan todos sus valores, porque `res.Headers` es un `http.Header`: usa `res.Headers.Values("Set-Cookie")`.

## Tipos de `Body`

| Tipo de `Body` | Content-Type inferido |
| --- | --- |
| `nil` | sin cuerpo, sin Content-Type |
| `gofetch.JSON(v)` | `application/json` |
| `string` | `text/plain;charset=UTF-8` |
| `[]byte` | ninguno |
| `url.Values` | `application/x-www-form-urlencoded;charset=UTF-8` |
| `io.Reader` | ninguno |
| valor que implementa `gofetch.BodyEncoder` | el que devuelva `EncodeBody()` |

Si el cuerpo implementa `io.Closer` (por ejemplo, un `*os.File`), `Fetch` lo cierra, igual que `net/http`.

Cualquier otro tipo devuelve un error que indica el tipo y sugiere `gofetch.JSON`. Si `v` no se puede serializar a JSON, el error aparece al ejecutar `Fetch`.

```go
type BodyEncoder interface {
	EncodeBody() (body io.Reader, contentType string, err error)
}
```

## Errores

- Los estados 4xx y 5xx **no** son errores: `err` es `nil` y hay que mirar `res.OK` (y `res.Status`, `res.StatusText`). Cuando hay error, la respuesta es `nil`.
- Los errores de verdad (red, contexto, cuerpo no soportado, JSON, más de un `Init`) llevan el prefijo `gofetch: ` una sola vez y envuelven el original, así que funcionan `errors.Is` y `errors.As`:

```go
res, err := gofetch.Fetch(endpoint, gofetch.Init{Signal: ctx})
if err != nil {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		// cancelado o timeout
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		// error de red de net/http
	}
	return err
}
```

Una respuesta sin cuerpo, como un `204 No Content`, no es JSON válido: `res.JSON[T]()` devuelve un error. Mira `res.Status` antes de decodificar si el servidor puede responder así.

## Cuándo llamar a `Close`

El cuerpo de la respuesta (`res.Body`) es perezoso y hay que cerrarlo para liberar la conexión:

- Si usas `res.Text()`, `res.Bytes()` o `res.JSON[T]()`, el cuerpo se lee entero y se cierra automáticamente, aunque haya error.
- Si no vas a leer el cuerpo (por ejemplo, porque `!res.OK` y no te interesa el detalle) o lo lees tú directamente desde `res.Body`, llama a `res.Close()`.

```go
res, err := gofetch.Fetch(endpoint)
if err != nil {
	return err
}
defer res.Close()
```

## Licencia

[MIT](LICENSE)
