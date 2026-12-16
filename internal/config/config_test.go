package config

import "testing"

func TestLoad(t *testing.T) {
	if c := Load(func(string) string { return "" }); c.Addr != ":8080" || c.DBFile != "data/shopping.db" {
		t.Errorf("defaults %+v", c)
	}
	env := map[string]string{"SHOPPING_ADDR": " :9000 ", "DATA_DIR": "/data"}
	if c := Load(func(k string) string { return env[k] }); c.Addr != ":9000" || c.DBFile != "/data/shopping.db" {
		t.Errorf("set %+v", c)
	}
}
