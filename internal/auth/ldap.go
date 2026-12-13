package auth

import (
	"crypto/tls"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"context"
	"github.com/go-ldap/ldap/v3"
)

// LDAPConfig is deliberately environment-driven: bind credentials must never
// be stored in the same SQLite file that regular operators can download.
type LDAPConfig struct {
	Enabled            bool
	URL                string
	BindDN             string
	BindPassword       string
	BaseDN             string
	UserFilter         string
	DisplayNameAttr    string
	EmailAttr          string
	StartTLS           bool
	InsecureSkipVerify bool
	AdminUsers         []string
	Timeout            time.Duration
}

func LDAPConfigFromEnv() LDAPConfig {
	cfg := LDAPConfig{
		URL:             strings.TrimSpace(os.Getenv("TIDEMARGIN_LDAP_URL")),
		BindDN:          strings.TrimSpace(os.Getenv("TIDEMARGIN_LDAP_BIND_DN")),
		BindPassword:    os.Getenv("TIDEMARGIN_LDAP_BIND_PASSWORD"),
		BaseDN:          strings.TrimSpace(os.Getenv("TIDEMARGIN_LDAP_BASE_DN")),
		UserFilter:      strings.TrimSpace(os.Getenv("TIDEMARGIN_LDAP_USER_FILTER")),
		DisplayNameAttr: strings.TrimSpace(os.Getenv("TIDEMARGIN_LDAP_DISPLAY_ATTR")),
		EmailAttr:       strings.TrimSpace(os.Getenv("TIDEMARGIN_LDAP_EMAIL_ATTR")),
	}
	cfg.StartTLS = envBool("TIDEMARGIN_LDAP_START_TLS")
	cfg.InsecureSkipVerify = envBool("TIDEMARGIN_LDAP_INSECURE_SKIP_VERIFY")
	cfg.Enabled = cfg.URL != "" && cfg.BaseDN != ""
	if cfg.UserFilter == "" {
		cfg.UserFilter = "(uid={username})"
	}
	if cfg.DisplayNameAttr == "" {
		cfg.DisplayNameAttr = "cn"
	}
	if cfg.EmailAttr == "" {
		cfg.EmailAttr = "mail"
	}
	if raw := os.Getenv("TIDEMARGIN_LDAP_ADMIN_USERS"); raw != "" {
		for _, item := range strings.Split(raw, ",") {
			if item = strings.TrimSpace(item); item != "" {
				cfg.AdminUsers = append(cfg.AdminUsers, item)
			}
		}
	}
	cfg.Timeout = 8 * time.Second
	if raw := os.Getenv("TIDEMARGIN_LDAP_TIMEOUT"); raw != "" {
		if d, err := time.ParseDuration(raw); err == nil && d > 0 {
			cfg.Timeout = d
		}
	}
	return cfg
}

func envBool(key string) bool {
	v, _ := strconv.ParseBool(os.Getenv(key))
	return v
}

type LDAPIdentity struct {
	Username    string
	DisplayName string
	Email       string
	DN          string
}

type LDAPClient struct {
	cfg LDAPConfig
}

func NewLDAPClient(cfg LDAPConfig) *LDAPClient { return &LDAPClient{cfg: cfg} }

func (c *LDAPClient) Enabled() bool { return c.cfg.Enabled }

func (c *LDAPClient) IsAdminUser(username string) bool {
	for _, candidate := range c.cfg.AdminUsers {
		if strings.EqualFold(candidate, username) {
			return true
		}
	}
	return false
}

// Authenticate performs a service bind, searches for exactly one user, then
// binds as that user to verify the password. Binding as the user (rather than
// comparing a password attribute) is what makes LDAP authentication meaningful.
func (c *LDAPClient) Authenticate(ctx context.Context, username, password string) (LDAPIdentity, error) {
	if !c.cfg.Enabled {
		return LDAPIdentity{}, ErrLDAPDisabled
	}
	if strings.TrimSpace(username) == "" || password == "" {
		return LDAPIdentity{}, errors.New("empty LDAP credentials")
	}
	if err := ctx.Err(); err != nil {
		return LDAPIdentity{}, err
	}
	conn, err := ldap.DialURL(c.cfg.URL, ldap.DialWithTLSConfig(&tls.Config{
		MinVersion:         tls.VersionTLS12,
		InsecureSkipVerify: c.cfg.InsecureSkipVerify, // explicitly opt-in for lab directories only
	}))
	if err != nil {
		return LDAPIdentity{}, fmt.Errorf("ldap dial: %w", err)
	}
	defer conn.Close()
	conn.SetTimeout(c.cfg.Timeout)
	if c.cfg.StartTLS {
		if err := conn.StartTLS(&tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: c.cfg.InsecureSkipVerify}); err != nil {
			return LDAPIdentity{}, fmt.Errorf("ldap starttls: %w", err)
		}
	}
	if c.cfg.BindDN != "" {
		if err := conn.Bind(c.cfg.BindDN, c.cfg.BindPassword); err != nil {
			return LDAPIdentity{}, fmt.Errorf("ldap service bind: %w", err)
		}
	}
	filter := strings.ReplaceAll(c.cfg.UserFilter, "{username}", ldap.EscapeFilter(username))
	req := ldap.NewSearchRequest(
		c.cfg.BaseDN, ldap.ScopeWholeSubtree, ldap.NeverDerefAliases, 2, int(c.cfg.Timeout.Seconds()), false,
		filter, []string{c.cfg.DisplayNameAttr, c.cfg.EmailAttr, "uid", "cn"}, nil,
	)
	result, err := conn.Search(req)
	if err != nil {
		return LDAPIdentity{}, fmt.Errorf("ldap search: %w", err)
	}
	if len(result.Entries) != 1 {
		return LDAPIdentity{}, errors.New("ldap user not found or ambiguous")
	}
	entry := result.Entries[0]
	if err := conn.Bind(entry.DN, password); err != nil {
		return LDAPIdentity{}, fmt.Errorf("ldap user bind: %w", err)
	}
	identity := LDAPIdentity{
		Username:    username,
		DisplayName: entry.GetAttributeValue(c.cfg.DisplayNameAttr),
		Email:       entry.GetAttributeValue(c.cfg.EmailAttr),
		DN:          entry.DN,
	}
	if identity.DisplayName == "" {
		identity.DisplayName = entry.GetAttributeValue("cn")
	}
	if identity.DisplayName == "" {
		identity.DisplayName = username
	}
	return identity, nil
}
