package main

// Connecting this home to Maktaba Cloud from the web (Epic 25; Manage → System → Cloud
// status): the claim code an admin got at app.maktaba.tv/homes and the subdomain they picked
// go into server.toml's [cloud], and this machine starts again, so the relay agent
// (maktaba-cloudlink) starts and redeems the code (supervisor.RelayWanted).
//
//	GET  /config/cloud          what the page needs to offer it (cloudDoc; never the code)
//	POST /config/cloud/connect  {"claim_code", "slug", "name"?}: 202 {restarting: true};
//	                            422 {errors: [{field, message}]}; 409 {error, detail} with
//	                            error already_claimed, joined_node, offline, not_here or
//	                            cannot_restart
//
// The agent redeems the code after the restart, so a code the cloud refuses (expired, its
// subdomain taken) is not known here: the home then stays configured and not claimed, and
// another connect replaces the code.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Hamza-Labs-Core/Maktaba/cmd/maktaba-server/internal/config"
	"github.com/Hamza-Labs-Core/Maktaba/cmd/maktaba-server/internal/supervisor"
	"github.com/Hamza-Labs-Core/Maktaba/shared/go/ports"
)

var (
	// cloudClaimCodeRE is a claim code, upper case: 8 characters, as the cloud mints them
	// (cloud/internal/stores MintClaim).
	cloudClaimCodeRE = regexp.MustCompile(`^[A-Z0-9]{8}$`)
	// cloudSlugRE is a home's subdomain, as the cloud takes it
	// (cloud/internal/handlers/servers slugRE).
	cloudSlugRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,28}[a-z0-9]$`)
)

// cloudNameMax bounds the home's label in the cloud, in characters.
const cloudNameMax = 60

// cloudDoc is GET /config/cloud's answer. It has no claim code, used or not.
type cloudDoc struct {
	// Configured: server.toml has what the relay agent needs to link, or it is linked.
	Configured bool `json:"configured"`
	// Claimed: the agent has its credentials, so the cloud accepted this home's claim.
	Claimed bool   `json:"claimed"`
	Enabled bool   `json:"enabled"`
	Slug    string `json:"slug"`
	Name    string `json:"name"`
	// CanConnect: this machine is a home that can take a claim and start again with it.
	CanConnect bool `json:"can_connect"`
	CanRestart bool `json:"can_restart"`
}

// cloudClaimed reports whether the relay agent has its credentials.
func cloudClaimed() bool {
	_, err := os.Stat(supervisor.RelayCredPath())
	return err == nil
}

// cloudRefusal is why this machine cannot be connected from the web ("": it can), whatever
// it is claimed.
func (c *configAdmin) cloudRefusal(file config.Config) (code, detail string) {
	switch {
	case supervisor.NodeJoined(file):
		return "joined_node", "this machine is joined to a home: connect the home instead"
	case c.singleRole:
		return "not_here", "this server runs one role only, and the relay agent runs with the whole home"
	case ports.Offline():
		return "offline", "this server runs offline, so it makes no link to Maktaba Cloud"
	case c.restart == nil && c.reload == nil:
		return "cannot_restart", "this server cannot restart itself"
	}
	return "", ""
}

func (c *configAdmin) cloudDocOf(file config.Config) cloudDoc {
	refused, _ := c.cloudRefusal(file)
	d := cloudDoc{
		Claimed:    cloudClaimed(),
		Enabled:    file.Cloud.Enabled,
		Slug:       strings.TrimSpace(file.Cloud.Slug),
		Name:       strings.TrimSpace(file.Cloud.Name),
		CanConnect: refused == "",
		CanRestart: c.restart != nil || c.reload != nil,
	}
	d.Configured = d.Claimed || (d.Enabled && d.Slug != "" && strings.TrimSpace(file.Cloud.ClaimCode) != "")
	return d
}

// cloudRoutes answers /config/cloud (false: not its path).
func (c *configAdmin) cloudRoutes(w http.ResponseWriter, r *http.Request) bool {
	switch {
	case r.URL.Path == "/config/cloud" && r.Method == http.MethodGet:
		file, _, err := config.LoadFrom(c.path)
		if err != nil {
			writeConfigJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return true
		}
		writeConfigJSON(w, http.StatusOK, c.cloudDocOf(file))
	case r.URL.Path == "/config/cloud/connect" && r.Method == http.MethodPost:
		c.cloudConnect(w, r)
	case r.URL.Path == "/config/cloud" || r.URL.Path == "/config/cloud/connect":
		http.Error(w, "method", http.StatusMethodNotAllowed)
	default:
		return false
	}
	return true
}

func (c *configAdmin) cloudConnect(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ClaimCode string `json:"claim_code"`
		Slug      string `json:"slug"`
		Name      string `json:"name"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&body); err != nil {
		writeConfigJSON(w, http.StatusBadRequest, map[string]string{"error": "the body: " + err.Error()})
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	file, _, err := config.LoadFrom(c.path)
	if err != nil {
		writeConfigJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if code, detail := c.cloudRefusal(file); code != "" {
		writeConfigJSON(w, http.StatusConflict, map[string]string{"error": code, "detail": detail})
		return
	}
	if cloudClaimed() {
		writeConfigJSON(w, http.StatusConflict, map[string]string{"error": "already_claimed",
			"detail": "this home is connected to Maktaba Cloud already"})
		return
	}
	code := strings.ToUpper(strings.TrimSpace(body.ClaimCode))
	slug := strings.TrimSpace(body.Slug)
	name := strings.TrimSpace(body.Name)
	var errs []config.FieldError
	if !cloudClaimCodeRE.MatchString(code) {
		errs = append(errs, config.FieldError{Field: "claim_code", Message: "the claim code is 8 letters and digits"})
	}
	if !cloudSlugRE.MatchString(slug) {
		errs = append(errs, config.FieldError{Field: "slug",
			Message: "2 to 30 lowercase letters, digits and hyphens, not starting or ending with a hyphen"})
	}
	if utf8.RuneCountInString(name) > cloudNameMax || strings.ContainsFunc(name, unicode.IsControl) {
		errs = append(errs, config.FieldError{Field: "name",
			Message: fmt.Sprintf("at most %d characters, on one line", cloudNameMax)})
	}
	if len(errs) > 0 {
		writeConfigJSON(w, http.StatusUnprocessableEntity, map[string]any{"errors": errs})
		return
	}
	file.Cloud.Enabled, file.Cloud.ClaimCode, file.Cloud.Slug = true, code, slug
	if name != "" {
		file.Cloud.Name = name
	}
	if err := file.SaveTo(c.path); err != nil {
		writeConfigJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	// the code signs a home in to the cloud: it is never logged
	fmt.Fprintf(os.Stderr, "[serve] Maktaba Cloud: connecting this home as %q, asked from the web; this server starts again\n", slug)
	c.postRestart(w)
}
