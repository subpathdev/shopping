// Command fakeidp runs the fake OpenID Connect provider for local
// development of the shopping service (see internal/auth/fakeidp). It has no
// passwords and is never to be used outside a developer's machine.
//
//	fakeidp -addr :9100 -client shopping -secret s3cret -user jan:Jan:shopping -user eve:Eve:other
package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/subpathdev/shopping/internal/auth/fakeidp"
)

type users []fakeidp.User

func (u *users) String() string { return fmt.Sprint(len(*u)) }

// Set reads sub:name:group,group.
func (u *users) Set(s string) error {
	p := strings.SplitN(s, ":", 3)
	if len(p) < 2 {
		return fmt.Errorf("%q is not sub:name[:group,group]", s)
	}
	usr := fakeidp.User{Sub: p[0], Name: p[1]}
	if len(p) == 3 && p[2] != "" {
		usr.Groups = strings.Split(p[2], ",")
	}
	*u = append(*u, usr)
	return nil
}

func main() {
	addr := flag.String("addr", "127.0.0.1:9100", "listen address")
	issuer := flag.String("issuer", "", "issuer URL (default http://<addr>)")
	client := flag.String("client", "shopping", "client id")
	secret := flag.String("secret", "", "client secret (empty: public client)")
	var us users
	endSession := flag.Bool("end-session", false, "advertise an end_session_endpoint, like Pocket ID")
	flag.Var(&us, "user", "sub:name:group,group (the first is the default; repeatable)")
	flag.Parse()
	if len(us) == 0 {
		us = users{{Sub: "jan", Name: "Jan", Groups: []string{"shopping"}}}
	}
	s := fakeidp.New(*client, *secret, us...)
	s.EndSession = *endSession
	s.Issuer = *issuer
	if s.Issuer == "" {
		s.Issuer = "http://" + *addr
	}
	srv := &http.Server{Addr: *addr, Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second}
	log.Printf("fake identity provider on %s (issuer %s)", *addr, s.Issuer)
	log.Fatal(srv.ListenAndServe())
}
