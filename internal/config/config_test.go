package config

import "testing"

func load(t *testing.T, env map[string]string) (Config, error) {
	t.Helper()
	return Load(func(k string) string { return env[k] })
}

func TestLoad(t *testing.T) {
	c, err := load(t, nil)
	if err != nil || c.Addr != ":8080" || c.MCPAddr != ":8081" || c.DBFile != "data/shopping.db" {
		t.Errorf("defaults %+v %v", c, err)
	}
	c, err = load(t, map[string]string{"SHOPPING_ADDR": " :9000 ", "SHOPPING_MCP_ADDR": ":9001", "DATA_DIR": "/data"})
	if err != nil || c.Addr != ":9000" || c.MCPAddr != ":9001" || c.DBFile != "/data/shopping.db" {
		t.Errorf("set %+v %v", c, err)
	}
	if _, err := load(t, map[string]string{"SHOPPING_ADDR": ":8081"}); err == nil {
		t.Error("the same port twice was accepted")
	}
}
