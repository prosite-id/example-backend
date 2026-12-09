package main

import (
	"html/template"
	"net/http"
)

type page struct {
	Path    string
	Title   string
	Content string
}

var pages = []page{
	{"/", "Beranda", "Selamat datang di situs kami."},
	{"/tentang", "Tentang", "Informasi tentang kami."},
	{"/kontak", "Kontak", "Hubungi kami kapan saja."},
}

var layout = template.Must(template.New("layout").Parse(`<!doctype html>
<html lang="id">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Page.Title}}</title>
<style>
*{box-sizing:border-box}
body{margin:0;font-family:system-ui,sans-serif;line-height:1.5}
nav{background:#222;padding:.5rem 1rem}
nav ul{list-style:none;margin:0;padding:0;display:flex;flex-wrap:wrap;gap:.5rem 1rem}
nav a{color:#fff;text-decoration:none;display:block;padding:.5rem}
nav a[aria-current="page"]{text-decoration:underline}
main{max-width:60rem;margin:0 auto;padding:1rem}
@media (max-width:600px){nav ul{flex-direction:column}}
</style>
</head>
<body>
<nav aria-label="Navigasi utama"><ul>
{{range .Pages}}<li><a href="{{.Path}}"{{if eq .Path $.Page.Path}} aria-current="page"{{end}}>{{.Title}}</a></li>
{{end}}</ul></nav>
<main><h1>{{.Page.Title}}</h1><p>{{.Page.Content}}</p></main>
</body>
</html>
`))

func registerSite(mux *http.ServeMux) {
	for _, p := range pages {
		pattern := "GET " + p.Path
		if p.Path == "/" {
			pattern = "GET /{$}"
		}
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_ = layout.Execute(w, map[string]any{"Pages": pages, "Page": p})
		})
	}
}
