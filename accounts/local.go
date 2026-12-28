// Local development only. Use distinct loopback databases and user-owned state.
package main

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"log"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"
)

func mustLocal(err error) {
	if err != nil {
		log.Printf("Failure class %T", err)
		if ce, ok := err.(mongo.CommandError); ok {
			log.Println(ce.Code, ce.Name)
		}
		log.Fatal("Local setup failed. Check the private data directory, database log and listener ports.")
	}
}

func issueLocalCert(dir string) {
	// The issuer private key is discarded. Only this instance's leaf key remains.
	key, err := rsa.GenerateKey(rand.Reader, 3072)
	mustLocal(err)
	now := time.Now()
	ca := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: prefix + " localhost development issuer"},
		NotBefore: now.Add(-time.Hour), NotAfter: now.AddDate(2, 0, 0), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	root, err := x509.CreateCertificate(rand.Reader, ca, ca, &key.PublicKey, key)
	mustLocal(err)
	pub := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: root})
	hostname, _ := os.Hostname()
	for i, service := range []string{"database", "site"} {
		leaf, err := rsa.GenerateKey(rand.Reader, 3072)
		mustLocal(err)
		cert := &x509.Certificate{SerialNumber: big.NewInt(int64(2 + i)), Subject: pkix.Name{CommonName: "localhost"},
			NotBefore: now.Add(-time.Hour), NotAfter: now.AddDate(1, 0, 0), DNSNames: []string{"localhost"}, IPAddresses: []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")},
			KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
		if service == "database" {
			cert.DNSNames = append(cert.DNSNames, hostname)
			cert.ExtKeyUsage = append(cert.ExtKeyUsage, x509.ExtKeyUsageClientAuth)
		}
		der, err := x509.CreateCertificate(rand.Reader, cert, ca, &leaf.PublicKey, key)
		mustLocal(err)
		pk, err := x509.MarshalPKCS8PrivateKey(leaf)
		mustLocal(err)
		pair := append(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pk})...)
		mustLocal(os.WriteFile(filepath.Join(dir, service+".pem"), pair, 0600))
	}
	mustLocal(os.WriteFile(filepath.Join(dir, "issuer.crt"), pub, 0600))
}

func local(cmd string) {
	dir := filepath.Join(os.Getenv("LOCALAPPDATA"), prefix+"-Local")
	if !filepath.IsAbs(dir) {
		log.Fatal("Use the Windows local launcher")
	}
	path := func(name string) string { return filepath.Join(dir, name) }
	if cmd == "local-init" {
		if _, err := os.Stat(path("issuer.crt")); os.IsNotExist(err) {
			issueLocalCert(dir)
		}
		for _, id := range []string{"owner", "runtime"} {
			if _, err := os.Stat(path(id + ".secret")); os.IsNotExist(err) {
				mustLocal(os.WriteFile(path(id+".secret"), []byte(rand.Text()+rand.Text()), 0600))
			}
		}
		return
	}
	if cmd != "local-serve" && cmd != "local-stop" {
		log.Fatal("Unknown local operation")
	}
	read := func(name string) []byte { b, err := os.ReadFile(path(name)); mustLocal(err); return b }
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(read("issuer.crt")) {
		log.Fatal("Local issuer unavailable")
	}
	opt := options.Client().SetHosts([]string{"127.0.0.1:278" + defaultListen[len(defaultListen)-2:]}).SetDirect(true).
		SetServerSelectionTimeout(4 * time.Second).SetTLSConfig(&tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12})
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	user := func(id string) options.Credential {
		return options.Credential{Username: database + "_" + id, Password: string(read(id + ".secret")), AuthSource: "admin", PasswordSet: true}
	}
	connect := func(id string) *mongo.Client {
		o := *opt
		if id != "" {
			o.SetAuth(user(id))
		}
		client, e := mongo.Connect(&o)
		mustLocal(e)
		return client
	}
	if cmd == "local-stop" {
		c := connect("owner")
		mustLocal(c.Ping(ctx, readpref.Primary()))
		_ = c.Database("admin").RunCommand(ctx, bson.D{{Key: "shutdown", Value: 1}, {Key: "timeoutSecs", Value: 1}}).Err()
		return
	}
	if _, err := os.Stat(path("ready")); os.IsNotExist(err) {
		admin := connect("owner")
		if admin.Ping(ctx, readpref.Primary()) != nil {
			bootstrap := connect("")
			owner := user("owner")
			mustLocal(bootstrap.Database("admin").RunCommand(ctx, bson.D{{Key: "createUser", Value: owner.Username}, {Key: "pwd", Value: owner.Password}, {Key: "roles", Value: bson.A{"userAdminAnyDatabase"}}}).Err())
			bootstrap.Disconnect(ctx)
			admin.Disconnect(ctx)
			admin = connect("owner")
		}
		mustLocal(admin.Database("admin").RunCommand(ctx, bson.D{{Key: "grantRolesToUser", Value: user("owner").Username}, {Key: "roles", Value: bson.A{bson.M{"role": "dbOwner", "db": database}, "hostManager"}}}).Err())
		db := admin.Database(database)
		mustLocal(initialize(ctx, db))
		role := database + "Runtime"
		adminDB := admin.Database("admin")
		for _, command := range []string{"createRole", "createUser"} {
			who := user("runtime")
			var d bson.D
			if command == "createRole" {
				d = bson.D{{Key: command, Value: role}, {Key: "privileges", Value: bson.A{bson.M{"resource": bson.M{"db": database, "collection": "accounts"}, "actions": bson.A{"find", "insert", "update", "remove", "listIndexes"}}}}, {Key: "roles", Value: bson.A{}}}
			} else {
				d = bson.D{{Key: command, Value: who.Username}, {Key: "pwd", Value: who.Password}, {Key: "roles", Value: bson.A{role}}}
			}
			if e := adminDB.RunCommand(ctx, d).Err(); e != nil {
				var ce mongo.CommandError
				ce, _ = e.(mongo.CommandError)
				if ce.Code != 51002 && ce.Code != 51003 {
					log.Fatalf("Local provisioning %s failed (%d)", command, ce.Code)
				}
			}
		}
		admin.Disconnect(ctx)
		mustLocal(os.WriteFile(path("ready"), []byte("1"), 0600))
	}
	if _, err := os.Stat(path("remote-clipboard-v1")); os.IsNotExist(err) {
		a := connect("owner")
		mustLocal(migrate(ctx, a.Database(database)))
		a.Disconnect(ctx)
		mustLocal(os.WriteFile(path("remote-clipboard-v1"), []byte("1"), 0600))
	}
	client := connect("runtime")
	defer client.Disconnect(context.Background())
	origin := "https://localhost:" + defaultListen[len(defaultListen)-4:]
	app, err := newService(ctx, client.Database(database), origin, true)
	mustLocal(err)
	mustLocal(app.configureGoogle(path(prefix + "-Google.env")))
	go app.cleanRemoteClips(context.Background())
	fmt.Println(origin)
	server := http.Server{Addr: defaultListen, Handler: app, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 45 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: time.Minute, MaxHeaderBytes: 16 << 10, TLSConfig: &tls.Config{MinVersion: tls.VersionTLS12}}
	mustLocal(server.ListenAndServeTLS(path("site.pem"), path("site.pem")))
}
