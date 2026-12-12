package persona_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/tomlawesome/birdcage/internal/persona"
)

// #141 review fix 3: a persona's "page not found" must be its product's
// own, not OpenCanary's Apache-shaped basicLogin 404. Each persona's
// rendered http.skin names a directory build/opencanary/skins/<skin>/ in
// this repo, and its 404.html is the stock page byte for byte.
//
// Names for the builder: the nas persona gets a skin of its own (any name
// but basicLogin, e.g. nginxDefault) with skins/<skin>/404.html; the
// server persona's skins/apacheDefault/404.html is added beside its
// index.html. The image build copies these over the skin's upstream 404.
// OpenCanary reads the file in text mode, which turns CRLF into LF: the
// builder has to read it in binary (or patch the Error resource) so the
// nginx page leaves with its CRLFs. The server page carries the token
// [[HOST]] (the request's Host, as Apache's ServerName) beside the
// [[BANNER]] token OpenCanary already fills; the builder adds the
// [[HOST]] substitution.
//
// Sources, read 2026-11-25:
//   - nginx 1.26.3 src/http/ngx_http_special_response.c
//     (raw.githubusercontent.com/nginx/nginx/release-1.26.3/...):
//     ngx_http_error_404_page is "<html>" CRLF "<head><title>404 Not
//     Found</title></head>" CRLF "<body>" CRLF "<center><h1>404 Not
//     Found</h1></center>" CRLF; the tail with server_tokens off (OMV
//     sets it, so the Server header is bare "nginx") is
//     ngx_http_error_tail: "<hr><center>nginx</center>" CRLF "</body>"
//     CRLF "</html>" CRLF. (The server_tokens-on tail would print
//     NGINX_VER there.)
//   - Apache httpd 2.4.58 modules/http/http_protocol.c,
//     ap_send_error_response: DOCTYPE_HTML_2_0 "<html><head>\n<title>"
//     title "</title>\n</head><body>\n<h1>" h1 "</h1>\n", then
//     get_canned_error_string for HTTP_NOT_FOUND ("<p>The requested URL
//     was not found on this server.</p>\n", no URL since 2.4.x), then
//     ap_psignature("<hr>\n") and "</body></html>\n". ap_psignature
//     (server/core.c) with ServerSignature On, which Debian/Ubuntu's
//     security.conf leaves on: "<address>" banner " Server at " name " Port
//     " port "</address>\n". DOCTYPE_HTML_2_0 is
//     <!DOCTYPE HTML PUBLIC "-//IETF//DTD HTML 2.0//EN">.
const (
	nginx404 = "<html>\r\n" +
		"<head><title>404 Not Found</title></head>\r\n" +
		"<body>\r\n" +
		"<center><h1>404 Not Found</h1></center>\r\n" +
		"<hr><center>nginx</center>\r\n" +
		"</body>\r\n" +
		"</html>\r\n"

	apache404 = "<!DOCTYPE HTML PUBLIC \"-//IETF//DTD HTML 2.0//EN\">\n" +
		"<html><head>\n" +
		"<title>404 Not Found</title>\n" +
		"</head><body>\n" +
		"<h1>Not Found</h1>\n" +
		"<p>The requested URL was not found on this server.</p>\n" +
		"<hr>\n" +
		"<address>[[BANNER]] Server at [[HOST]] Port 80</address>\n" +
		"</body></html>\n"
)

func skin404(t *testing.T, name string) (skin string, body []byte) {
	t.Helper()
	raw, err := persona.Render(personaFS(), name, "office-nas", "192.0.2.10")
	if err != nil {
		t.Fatalf("Render(%s): %v", name, err)
	}
	var conf map[string]any
	if err := json.Unmarshal(raw, &conf); err != nil {
		t.Fatal(err)
	}
	skin, _ = conf["http.skin"].(string)
	if skin == "" {
		t.Fatalf("%s: no http.skin", name)
	}
	body, err = os.ReadFile(filepath.Join(repoRoot, "build/opencanary/skins", skin, "404.html"))
	if err != nil {
		t.Fatalf("%s: skin %q has no 404.html in this repo: %v", name, skin, err)
	}
	return skin, body
}

func TestNasNotFoundIsStockNginx(t *testing.T) {
	skin, body := skin404(t, "nas")
	if skin == "basicLogin" {
		t.Error("nas still uses OpenCanary's basicLogin skin, whose 404 is Apache-shaped")
	}
	if string(body) != nginx404 {
		t.Errorf("nas 404.html = %q, want stock nginx (server_tokens off) %q", body, nginx404)
	}
}

func TestServerNotFoundIsStockUbuntuApache(t *testing.T) {
	_, body := skin404(t, "server")
	if string(body) != apache404 {
		t.Errorf("server 404.html = %q, want stock Apache 2.4.58 %q", body, apache404)
	}
}
