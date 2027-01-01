package httpapi

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"html"
	"io"
	"log"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/crewjam/saml"
	"github.com/crewjam/saml/samlsp"
	"github.com/fxamacker/cbor/v2"
	"github.com/go-jose/go-jose/v4"
	"github.com/pquerna/otp/totp"

	"github.com/morganzwest/hoursettle/internal/app"
	"github.com/morganzwest/hoursettle/internal/testdb"
)

func (p *person) login(email string, want int) any {
	p.w.t.Helper()
	return p.call("POST", "/api/login", obj{"email": email, "password": password}, want)
}

// auth changes the authentication panel, keeping whatever is not given.
func (p *person) auth(changes obj, want int) any {
	p.w.t.Helper()
	panel := p.get("/api/auth").(obj)
	in := obj{}
	for _, k := range []string{"password", "passkeys", "codes", "domains", "create", "oidc", "saml", "scim"} {
		in[k] = panel[k]
	}
	for k, v := range changes {
		in[k] = v
	}
	return p.call("PUT", "/api/auth", in, want)
}

func (w *world) code(secret string) obj {
	w.t.Helper()
	code, err := totp.GenerateCode(secret, w.now)
	if err != nil {
		w.t.Fatal(err)
	}
	return obj{"code": code}
}

func TestAuthenticatorCodes(t *testing.T) {
	w := newWorld(t, "2026-04-02")
	priya := w.admin()
	sam := w.join(priya, "sam@example.com", "member")

	setup := sam.call("POST", "/api/account/codes", nil, 200)
	secret := at(setup, "secret").(string)
	if !strings.HasPrefix(at(setup, "qr").(string), "data:image/png;base64,") {
		t.Error("no QR code to scan")
	}
	w.expect("on before it is confirmed", at(sam.get("/api/account"), "codes"), false)
	sam.call("POST", "/api/account/codes/finish", obj{"code": "000000"}, 422)
	recovery := at(sam.call("POST", "/api/account/codes/finish", w.code(secret), 200), "recoveryCodes").([]any)
	w.expect("recovery codes", len(recovery), 10)
	sam.call("POST", "/api/account/codes", nil, 409)

	// The password alone is not enough, and a code works once.
	again := w.visitor()
	w.expect("step", at(again.login("sam@example.com", 200), "step"), "code")
	w.expect("not signed in yet", at(again.get("/api/session"), "user"), nil)
	again.call("GET", "/api/projects", nil, 401)
	again.call("POST", "/api/login/code", w.code(secret), 422) // used to confirm
	w.now = w.now.Add(30 * time.Second)
	again.call("POST", "/api/login/code", w.code(secret), 200)
	again.get("/api/projects")

	// So does a recovery code, however it is typed.
	again.login("sam@example.com", 200)
	first := strings.ToUpper(strings.ReplaceAll(recovery[0].(string), "-", " "))
	again.call("POST", "/api/login/code", obj{"code": first}, 200)
	w.expect("recovery codes left", at(again.get("/api/account"), "recoveryCodes"), 9)
	again.login("sam@example.com", 200)
	again.call("POST", "/api/login/code", obj{"code": first}, 422)

	// A password reset does not get around the code.
	link := at(priya.call("POST", "/api/people/"+str(sam.id)+"/reset", nil, 200), "secret").(string)
	reset := w.visitor()
	w.expect("step after a reset", at(reset.call("POST", "/api/links/"+link, obj{"password": password}, 200), "step"), "code")
	reset.call("GET", "/api/projects", nil, 401)

	// Guessing locks the codes for a while, even for the right one.
	w.now = w.now.Add(30 * time.Second)
	for range 4 { // after the one above
		reset.call("POST", "/api/login/code", obj{"code": "000000"}, 422)
	}
	reset.call("POST", "/api/login/code", w.code(secret), 409)
	w.now = w.now.Add(16 * time.Minute)
	reset.call("POST", "/api/login/code", w.code(secret), 401) // and the password step is too old now
	reset.login("sam@example.com", 200)
	reset.call("POST", "/api/login/code", w.code(secret), 200)
}

func TestRequiringCodes(t *testing.T) {
	w := newWorld(t, "2026-04-02")
	priya := w.admin()
	w.join(priya, "sam@example.com", "member")
	priya.auth(obj{"codes": "required"}, 204)

	sam := w.visitor()
	w.expect("step", at(sam.login("sam@example.com", 200), "step"), "enrol")
	sam.call("GET", "/api/projects", nil, 401)
	sam.call("POST", "/api/login/code", obj{"code": "000000"}, 401) // not that step
	secret := at(sam.call("POST", "/api/login/enrol", nil, 200), "secret").(string)
	w.expect("recovery codes", len(at(sam.call("POST", "/api/login/enrol/finish", w.code(secret), 200), "recoveryCodes").([]any)), 10)
	sam.get("/api/projects")
	sam.call("DELETE", "/api/account/codes", nil, 409)

	// Losing the phone needs an admin.
	priya.call("POST", "/api/people/"+str(at(sam.get("/api/session"), "user", "id"))+"/reset-sign-in", nil, 204)
	sam.call("GET", "/api/projects", nil, 401)
	w.expect("step after a reset", at(sam.login("sam@example.com", 200), "step"), "enrol")

	// An unlocked computer is not enough to change how someone signs in.
	w.now = w.now.Add(16 * time.Minute)
	w.expect("reason", at(priya.auth(obj{"codes": "off"}, 403), "code"), "recent")
	priya.call("POST", "/api/account/passkeys", nil, 403)
	priya.get("/api/auth")
}

// securityKey stands in for the part of a phone or laptop that holds passkeys.
type securityKey struct {
	id, user []byte
	key      *ecdsa.PrivateKey
	count    byte
}

var b64 = base64.RawURLEncoding

func (k *securityKey) sign(kind string, flags byte, challenge, origin string, extra []byte) (client, auth []byte) {
	client, _ = json.Marshal(obj{"type": kind, "challenge": challenge, "origin": origin})
	host := sha256.Sum256([]byte("hoursettle.test"))
	k.count++
	auth = append(host[:], flags, 0, 0, 0, k.count)
	return client, append(auth, extra...)
}

func (k *securityKey) create(options any) obj {
	k.key, _ = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	k.id = []byte(rand.Text())
	k.user, _ = b64.DecodeString(at(options, "user", "id").(string))
	point, _ := k.key.PublicKey.Bytes()
	public, _ := cbor.Marshal(map[int]any{1: 2, 3: -7, -1: 1, -2: point[1:33], -3: point[33:]})
	extra := append(make([]byte, 16), 0, byte(len(k.id)))
	client, auth := k.sign("webauthn.create", 0x45, at(options, "challenge").(string), address, append(append(extra, k.id...), public...))
	object, _ := cbor.Marshal(map[string]any{"fmt": "none", "attStmt": map[string]any{}, "authData": auth})
	return obj{"id": b64.EncodeToString(k.id), "rawId": b64.EncodeToString(k.id), "type": "public-key",
		"response": obj{"clientDataJSON": b64.EncodeToString(client), "attestationObject": b64.EncodeToString(object)}}
}

func (k *securityKey) answer(options any, flags byte, origin string) obj {
	client, auth := k.sign("webauthn.get", flags, at(options, "challenge").(string), origin, nil)
	hash := sha256.Sum256(client)
	digest := sha256.Sum256(append(bytes.Clone(auth), hash[:]...))
	signature, _ := k.key.Sign(rand.Reader, digest[:], crypto.SHA256)
	return obj{"response": obj{"id": b64.EncodeToString(k.id), "rawId": b64.EncodeToString(k.id), "type": "public-key",
		"response": obj{"clientDataJSON": b64.EncodeToString(client), "authenticatorData": b64.EncodeToString(auth),
			"signature": b64.EncodeToString(signature), "userHandle": b64.EncodeToString(k.user)}}}
}

func TestPasskeys(t *testing.T) {
	w := newWorld(t, "2026-04-02")
	priya := w.admin()
	priya.auth(obj{"codes": "required"}, 204)

	key := &securityKey{}
	options := priya.call("POST", "/api/account/passkeys", nil, 200)
	made := obj{"name": "Laptop", "response": key.create(options)}
	priya.call("POST", "/api/account/passkeys/finish", made, 204)
	priya.call("POST", "/api/account/passkeys/finish", made, 422) // that challenge is spent
	w.expect("passkey", at(priya.get("/api/account"), "passkeys", 0, "name"), "Laptop")

	v := w.visitor()
	begin := func() any { t.Helper(); return v.call("POST", "/api/login/passkey", nil, 200) }
	finish := "/api/login/passkey/finish"
	v.call("POST", finish, key.answer(begin(), 0x01, address), 422)               // no fingerprint or PIN
	v.call("POST", finish, key.answer(begin(), 0x05, "http://evil.example"), 422) // made on another site
	impostor := &securityKey{id: key.id, user: key.user}
	impostor.key, _ = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	v.call("POST", finish, impostor.answer(begin(), 0x05, address), 422)
	v.call("GET", "/api/projects", nil, 401)

	// A passkey is enough by itself, even where codes are required.
	answer := key.answer(begin(), 0x05, address)
	w.expect("user", at(v.call("POST", finish, answer, 200), "user", "name"), "Priya")
	v.get("/api/projects")
	w.visitor().call("POST", finish, answer, 422)

	v.auth(obj{"passkeys": false}, 204)
	w.visitor().call("POST", "/api/login/passkey", nil, 409)
	v.auth(obj{"passkeys": true}, 204)
	id := str(at(v.get("/api/account"), "passkeys", 0, "id"))
	v.call("DELETE", "/api/account/passkeys/"+id, nil, 204)
	v.call("POST", finish, key.answer(begin(), 0x05, address), 422)
}

// issuer is an OpenID Connect provider that agrees to whatever it is told.
type issuer struct {
	*httptest.Server
	key       *rsa.PrivateKey
	claims    obj
	now       func() time.Time
	challenge string
}

func newIssuer(w *world) *issuer {
	i := &issuer{now: func() time.Time { return w.now }}
	i.key, _ = rsa.GenerateKey(rand.Reader, 2048)
	mux := http.NewServeMux()
	reply := func(v any) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 200, v) }
	}
	i.Server = httptest.NewServer(mux)
	w.t.Cleanup(i.Close)
	mux.HandleFunc("/.well-known/openid-configuration", reply(obj{
		"issuer": i.URL, "authorization_endpoint": i.URL + "/auth", "token_endpoint": i.URL + "/token", "jwks_uri": i.URL + "/keys",
		"id_token_signing_alg_values_supported": []string{"RS256"},
	}))
	mux.HandleFunc("/keys", reply(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: i.key.Public(), KeyID: "k", Algorithm: "RS256", Use: "sig"}}}))
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		_, secret, _ := r.BasicAuth()
		hash := sha256.Sum256([]byte(r.FormValue("code_verifier")))
		if secret != "client-secret" || r.FormValue("code") != "good" || b64.EncodeToString(hash[:]) != i.challenge {
			writeJSON(w, 400, obj{"error": "invalid_grant"})
			return
		}
		signer, _ := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: i.key}, (&jose.SignerOptions{}).WithHeader("kid", "k"))
		body, _ := json.Marshal(i.claims)
		signed, _ := signer.Sign(body)
		token, _ := signed.CompactSerialize()
		writeJSON(w, 200, obj{"access_token": "x", "token_type": "Bearer", "id_token": token})
	})
	return i
}

// visit follows a browser visit one step and returns where it leads.
func (p *person) visit(address string) *url.URL {
	p.w.t.Helper()
	p.http.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := p.http.Get(address)
	if err != nil {
		p.w.t.Fatal(err)
	}
	res.Body.Close()
	to, err := res.Location()
	if err != nil {
		p.w.t.Fatalf("%s: %d and no redirect", address, res.StatusCode)
	}
	return to
}

// sso signs in at the issuer as someone, and returns the notice left if that
// was refused. change can spoil the claims.
func (p *person) sso(i *issuer, subject, email string, change func(obj)) any {
	p.w.t.Helper()
	at1 := p.visit(address + "/api/sso/oidc?next=/time")
	q := at1.Query()
	if !strings.HasPrefix(at1.String(), i.URL+"/auth?") || q.Get("code_challenge_method") != "S256" || q.Get("redirect_uri") != address+"/api/sso/oidc/callback" {
		p.w.t.Fatalf("sent to %s", at1)
	}
	i.challenge = q.Get("code_challenge")
	i.claims = obj{
		"iss": i.URL, "aud": q.Get("client_id"), "sub": subject, "email": email, "name": "Someone New", "nonce": q.Get("nonce"),
		"iat": i.now().Unix(), "exp": i.now().Add(time.Hour).Unix(),
	}
	if change != nil {
		change(i.claims)
	}
	to := p.visit(address + "/api/sso/oidc/callback?code=good&state=" + q.Get("state"))
	notice := at(p.get("/api/session"), "notice")
	if want := map[bool]string{true: "/time", false: "/login"}[notice == nil]; to.Path != want {
		p.w.t.Errorf("sent to %s, want %s", to.Path, want)
	}
	return notice
}

func TestOpenIDConnect(t *testing.T) {
	w := newWorld(t, "2026-04-02")
	priya := w.admin()
	provider := newIssuer(w)
	on := obj{"on": true, "name": "Example ID", "issuer": provider.URL, "clientId": "hours", "secret": "client-secret"}
	priya.auth(obj{"oidc": on}, 422) // no domains yet
	priya.auth(obj{"oidc": obj{"on": true, "name": "", "issuer": provider.URL + "/wrong", "clientId": "hours", "secret": "x"}, "domains": []string{"example.com"}}, 422)
	priya.auth(obj{"oidc": on, "domains": []string{" @Example.com "}}, 204)
	if strings.Contains(str(priya.get("/api/auth")), "client-secret") {
		t.Error("the panel shows the client-secret")
	}
	w.expect("the button's name", at(w.visitor().get("/api/session"), "options", "oidc"), "Example ID")

	// Invited people join with the role and team they were invited with.
	team := priya.team("Success", false, priya)
	priya.call("POST", "/api/invites", obj{"email": "maya@example.com", "role": "manager", "teamId": json.RawMessage(team)}, 200)
	maya := w.visitor()
	w.expect("notice", maya.sso(provider, "m1", "Maya@example.com", nil), nil)
	user := at(maya.get("/api/session"), "user")
	w.expect("role", at(user, "role"), "manager")
	w.expect("team", at(user, "teams", 0, "name"), "Success")

	// They are known by the provider's ID for them from then on.
	w.expect("notice", w.visitor().sso(provider, "m1", "maya.new@example.com", nil), nil)
	w.expect("people", len(at(priya.get("/api/people"), "users").([]any)), 2)

	refused := func(want, subject, email string, change func(obj)) {
		t.Helper()
		v := w.visitor()
		if got := fmt.Sprint(v.sso(provider, subject, email, change)); !strings.Contains(got, want) {
			t.Errorf("notice %q, want %q", got, want)
		}
		v.call("GET", "/api/projects", nil, 401)
	}
	refused("no account", "n1", "new@example.com", nil)
	refused("not from an email domain", "n2", "priya@elsewhere.example", nil)
	refused("Confirm your email", "n3", "priya@example.com", func(c obj) { c["email_verified"] = false })
	refused("did not work", "p1", "priya@example.com", func(c obj) { c["nonce"] = "other" })
	refused("did not work", "p1", "priya@example.com", func(c obj) { c["aud"] = "another app" })
	refused("did not work", "p1", "priya@example.com", func(c obj) { c["exp"] = w.now.Add(-time.Hour).Unix() })
	v := w.visitor()
	v.visit(address + "/api/sso/oidc")
	v.visit(address + "/api/sso/oidc/callback?code=good&state=guess")
	v.call("GET", "/api/projects", nil, 401)

	priya.auth(obj{"create": true}, 204)
	fresh := w.visitor()
	w.expect("notice", fresh.sso(provider, "n1", "new@example.com", nil), nil)
	w.expect("role", at(fresh.get("/api/session"), "user", "role"), "member")

	// Passwords can only go once an admin has shown that SSO works.
	priya.auth(obj{"password": false}, 409)
	w.expect("notice", priya.sso(provider, "p1", "priya@example.com", nil), nil)
	priya.auth(obj{"password": false}, 204)
	w.visitor().login("priya@example.com", 409)
	off := obj{"on": false, "name": "", "issuer": provider.URL, "clientId": "hours"}
	priya.auth(obj{"oidc": off}, 422)

	// The way back in if the provider breaks, run on the server.
	link, err := w.app.Unlock(t.Context(), "priya@example.com")
	if err != nil {
		t.Fatal(err)
	}
	back := w.visitor()
	back.call("POST", strings.Replace(link, address+"/join/", "/api/links/", 1), obj{"password": password}, 200)
	back.auth(obj{"oidc": off}, 204)
	if _, err := w.app.Unlock(t.Context(), "new@example.com"); err == nil {
		t.Error("unlocked someone who is not an admin")
	}

	// A stored secret is never sent to a different provider.
	on["issuer"], on["secret"] = newIssuer(w).URL, ""
	back.auth(obj{"oidc": on}, 422)
}

// samlProvider is an identity provider, signed in as someone.
type samlProvider struct {
	saml.IdentityProvider
	session saml.Session
	service *saml.EntityDescriptor
}

func (p *samlProvider) GetSession(http.ResponseWriter, *http.Request, *saml.IdpAuthnRequest) *saml.Session {
	return &p.session
}

func (p *samlProvider) GetServiceProvider(_ *http.Request, id string) (*saml.EntityDescriptor, error) {
	if id != p.service.EntityID {
		return nil, os.ErrNotExist
	}
	return p.service, nil
}

func newSAMLProvider(w *world) *samlProvider {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	template := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	raw, _ := x509.CreateCertificate(rand.Reader, template, template, key.Public(), key)
	certificate, _ := x509.ParseCertificate(raw)
	base, _ := url.Parse("https://id.example")
	p := &samlProvider{IdentityProvider: saml.IdentityProvider{
		Key: key, Certificate: certificate, MetadataURL: *base.JoinPath("metadata"), SSOURL: *base.JoinPath("sso"), Logger: log.New(io.Discard, "", 0),
	}}
	p.SessionProvider, p.ServiceProviderProvider = p, p
	res, err := w.visitor().http.Get(address + "/api/sso/saml/metadata")
	if err != nil {
		w.t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	if p.service, err = samlsp.ParseMetadata(body); err != nil {
		w.t.Fatalf("%v in %s", err, body)
	}
	return p
}

var hidden = regexp.MustCompile(`name="(\w+)" value="([^"]*)"`)

// answer signs the person in at the provider and returns the form it has the
// browser post.
func (p *samlProvider) answer(to *url.URL) url.Values {
	page := httptest.NewRecorder()
	p.ServeSSO(page, httptest.NewRequest("GET", to.String(), nil))
	form := url.Values{}
	for _, m := range hidden.FindAllStringSubmatch(page.Body.String(), -1) {
		form.Set(m[1], html.UnescapeString(m[2]))
	}
	return form
}

func TestSAML(t *testing.T) {
	w := newWorld(t, "2026-04-02")
	w.now = time.Now() // the SAML library has its own clock
	priya := w.admin()
	provider := newSAMLProvider(w)
	metadata, _ := xml.Marshal(provider.Metadata())
	on := obj{"on": true, "name": "", "metadata": string(metadata)}
	priya.auth(obj{"saml": obj{"on": true, "metadata": "<nonsense/>"}, "domains": []string{"example.com"}}, 422)
	priya.auth(obj{"saml": on, "domains": []string{"example.com"}, "create": true}, 204)
	w.expect("the button's name", at(w.visitor().get("/api/session"), "options", "saml"), "SSO")

	provider.session = saml.Session{
		ID: "s", Index: "s", CreateTime: w.now, ExpireTime: w.now.Add(time.Hour),
		NameID: "u-1", UserEmail: "maya@example.com", UserCommonName: "Maya Lind",
	}
	// The provider's page posts from its own site, so without the cookie.
	send := func(form url.Values) *http.Response {
		t.Helper()
		req, _ := http.NewRequest("POST", address+"/api/sso/saml/acs", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Sec-Fetch-Site", "cross-site")
		elsewhere := w.visitor()
		elsewhere.http.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		res, err := elsewhere.http.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res
	}
	post := func(form url.Values) {
		t.Helper()
		res := send(form)
		if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/api/sso/saml/finish" {
			t.Fatalf("got %d to %q", res.StatusCode, res.Header.Get("Location"))
		}
	}
	const finish = address + "/api/sso/saml/finish"

	maya := w.visitor()
	form := provider.answer(maya.visit(address + "/api/sso/saml?next=/clients"))

	// A form of more than 256 KB is not read, and does not use up the request.
	form.Set("padding", strings.Repeat("a", 256<<10))
	w.expect("a form that is too large", send(form).StatusCode, http.StatusBadRequest)
	form.Del("padding")
	post(form)

	// Only the browser that asked can collect the answer, and only once.
	thief := w.visitor()
	w.expect("a stranger", thief.visit(finish).Path, "/login")
	thief.call("GET", "/api/projects", nil, 401)
	w.expect("sent to", maya.visit(finish).Path, "/clients")
	w.expect("name", at(maya.get("/api/session"), "user", "name"), "Maya Lind")
	post(form)
	w.expect("a replay", w.visitor().visit(finish).Path, "/login")

	// An answer that has been changed, or signed by someone else, is refused.
	spoil := func(from *samlProvider, change func(string) string) {
		t.Helper()
		v := w.visitor()
		form := from.answer(v.visit(address + "/api/sso/saml"))
		body, err := base64.StdEncoding.DecodeString(form.Get("SAMLResponse"))
		if err != nil || len(body) == 0 {
			t.Fatal("no response to change")
		}
		form.Set("SAMLResponse", base64.StdEncoding.EncodeToString([]byte(change(string(body)))))
		post(form)
		w.expect("a changed answer", v.visit(finish).Path, "/login")
		v.call("GET", "/api/projects", nil, 401)
	}
	spoil(provider, func(s string) string { return strings.ReplaceAll(s, "maya@example.com", "priya@example.com") })
	impostor := newSAMLProvider(w)
	impostor.session = provider.session
	spoil(impostor, func(s string) string { return s })
}

func TestStayingOnThisSite(t *testing.T) {
	for path, want := range map[string]string{
		"/clients/4?tab=work": "/clients/4?tab=work", "": "/", "https://evil.example": "/", "//evil.example": "/", `/\evil.example`: "/", "/\t/evil.example": "/",
	} {
		if got := localPath(path); got != want {
			t.Errorf("localPath(%q) = %q, want %q", path, got, want)
		}
	}
}

// Browsers tie passkeys to a name, so with a number for an address everything
// else has to work without them.
func TestNumberForAnAddress(t *testing.T) {
	t.Parallel()
	a, err := app.New(testdb.New(t), app.Options{URL: "http://192.168.1.20:8080"})
	if err != nil {
		t.Fatal(err)
	}
	if o, err := a.SignInOptions(t.Context()); err != nil || o.Passkeys || !o.Password {
		t.Errorf("got %+v, %v", o, err)
	}
	if _, _, err := a.StartPasskeyLogin(t.Context()); err == nil {
		t.Error("started signing in with a passkey")
	}
}

// Checking a password takes a lot of memory, and lets somebody at an open
// session guess, so neither staff nor clients can do it quickly.
func TestOwnPasswordCannotBeGuessed(t *testing.T) {
	w := newWorld(t, "2026-02-10")
	priya := w.admin()
	client := priya.add("/api/clients", obj{"name": "Harbour"})
	ana := priya.contact(client, "ana@example.com")
	for who, path := range map[*person]string{w.join(priya, "sam@example.com", "member"): "/api/account/password", ana: "/api/portal/password"} {
		for range 5 {
			who.call("POST", path, obj{"current": "not this one", "new": password}, 422)
		}
		who.call("POST", path, obj{"current": password, "new": password}, 429)
	}
}

// After a backup is restored, whoever could get in with what was in it has to
// sign in again, and no old link works.
func TestSignOutEveryone(t *testing.T) {
	w := newWorld(t, "2026-02-10")
	priya := w.admin()
	client := priya.add("/api/clients", obj{"name": "Harbour"})
	priya.contact(client, "ana@example.com") // so that the portal is on
	invite := at(priya.call("POST", "/api/invites", obj{"email": "kim@example.com", "role": "member"}, 200), "secret").(string)
	w.visitor().get("/api/links/" + invite)
	reset := at(priya.call("POST", "/api/clients/"+client+"/contacts", obj{"name": "Bo", "email": "bo@example.com"}, 200), "secret").(string)
	w.visitor().get("/api/portal/links/" + reset)
	// Tests keep sessions in memory, so this one stands for the real ones.
	if _, err := w.pool.Exec(t.Context(), `INSERT INTO sessions VALUES ('one', '', now() + interval '1 day')`); err != nil {
		t.Fatal(err)
	}
	if err := w.app.SignOutEveryone(t.Context()); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := w.pool.QueryRow(t.Context(), `SELECT count(*) FROM sessions`).Scan(&left); err != nil || left != 0 {
		t.Errorf("%d sessions left, %v", left, err)
	}
	w.visitor().call("GET", "/api/links/"+invite, nil, 404)
	w.visitor().call("GET", "/api/portal/links/"+reset, nil, 404)
}
