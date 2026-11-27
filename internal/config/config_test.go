package config

import "testing"

func TestValidationRequiresSafeInviteConfiguration(t *testing.T) {
	var c Config
	c.Server.Listen = "127.0.0.1:3001"
	c.Server.PublicOrigin = "https://git.example"
	c.Server.BasePath = "/-/plus"
	c.Gitea.BaseURL = "http://127.0.0.1:3000"
	c.Storage.Database = "/tmp/plus.db"
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	c.Invites.Enabled = true
	if err := c.Validate(); err == nil {
		t.Fatal("accepted invitations without verified policy and credentials")
	}
	c.OAuth.ClientID = "client"
	c.OAuth.ClientSecretFile = "/secret"
	c.OAuth.SessionKeyFile = "/key"
	c.Invites.AdminTokenFile = "/token"
	c.Invites.RegistrationPolicyConfirmed = true
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	c.Gitea.BaseURL = "https://remote.example"
	if err := c.Validate(); err == nil {
		t.Fatal("accepted remote provisioning endpoint")
	}
	c.Invites.Enabled = false
	c.Server.Listen = "0.0.0.0:3001"
	if err := c.Validate(); err == nil {
		t.Fatal("accepted public listener")
	}
}
