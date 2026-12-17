package config

import "testing"

func TestLoad(t *testing.T) {
	c, err := Load(func(string) string { return "" })
	if err != nil || c.Addr != ":8080" || c.DBFile != "data/shopping.db" || c.DefaultLanguage.String() != "de" || c.Location.String() != "Europe/Berlin" {
		t.Errorf("defaults %+v %v", c, err)
	}
	env := map[string]string{"SHOPPING_ADDR": " :9000 ", "DATA_DIR": "/data", "DEFAULT_LANGUAGE": "EN", "TIMEZONE": "UTC"}
	c, err = Load(func(k string) string { return env[k] })
	if err != nil || c.Addr != ":9000" || c.DBFile != "/data/shopping.db" || c.DefaultLanguage.String() != "en" || c.Location.String() != "UTC" {
		t.Errorf("set %+v %v", c, err)
	}
}

func TestLoadRefusesBadValues(t *testing.T) {
	for k, v := range map[string]string{"DEFAULT_LANGUAGE": "german", "TIMEZONE": "Mars/Olympus"} {
		if _, err := Load(func(key string) string {
			if key == k {
				return v
			}
			return ""
		}); err == nil {
			t.Errorf("%s=%s was accepted", k, v)
		}
	}
}
