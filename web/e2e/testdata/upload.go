// Command upload exercises the isolated test server with the actual SFTP
// protocol. Read credentials only from stdin, never command arguments.
package main

import (
	"encoding/json"
	"fmt"
	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
	"net"
	"os"
	"time"
)

func main() {
	var input struct{ Username, Password, Fingerprint, Content string }
	if err := json.NewDecoder(os.Stdin).Decode(&input); err != nil {
		panic(err)
	}
	conn, err := ssh.Dial("tcp", "127.0.0.1:18022", &ssh.ClientConfig{
		User: input.Username, Auth: []ssh.AuthMethod{ssh.Password(input.Password)},
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			if input.Fingerprint != ssh.FingerprintSHA256(key) {
				return fmt.Errorf("host fingerprint mismatch")
			}
			return nil
		},
		Timeout: 3 * time.Second,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer conn.Close()
	client, err := sftp.NewClient(conn)
	if err != nil {
		panic(err)
	}
	defer client.Close()
	f, err := client.Create("/upload/branch.cfg")
	if err != nil {
		panic(err)
	}
	if _, err = f.Write([]byte(input.Content)); err != nil {
		panic(err)
	}
	if err = f.Close(); err != nil {
		panic(err)
	}
}
