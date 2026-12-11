// Copyright © 2017 Ricardo Aravena <raravena80@gmail.com>
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package test

import (
	"fmt"
	glssh "github.com/gliderlabs/ssh"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
	"io"
	"net"
	"os/exec"
	"regexp"
)

// MockSSHKey Mock SSH key for tests
type MockSSHKey struct {
	Keyname string
	Content []byte
	Privkey agent.AddedKey
	Pubkey  ssh.PublicKey
}

// SetupSSHAgent Setup and SSH agent for tests
func SetupSSHAgent(socketFile string) {
	done := make(chan string, 1)
	a := agent.NewKeyring()
	ln, err := net.Listen("unix", socketFile)
	if err != nil {
		panic(fmt.Sprintf("Couldn't create socket for tests %v", err))
	}

	go func(done chan<- string) {
		// Need to wait until the socket is setup
		firstTime := true
		for {
			if firstTime {
				done <- socketFile
				firstTime = false
			}
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c io.ReadWriteCloser) {
				defer func() { _ = c.Close() }()
				_ = agent.ServeAgent(a, c)
			}(c)
		}

	}(done)
	<-done
}

// AddKeytoSSHAgent Adds a private key to the ssh agent
func AddKeytoSSHAgent(key agent.AddedKey, s string) {
	aConn, _ := net.Dial("unix", s)
	sshAgent := agent.NewClient(aConn)
	_ = sshAgent.Add(key)
}

// RemoveKeyfromSSHAgent Removes a key from the ssh agent
func RemoveKeyfromSSHAgent(key ssh.PublicKey, s string) {
	aConn, _ := net.Dial("unix", s)
	sshAgent := agent.NewClient(aConn)
	_ = sshAgent.Remove(key)
}

// StartSSHServerForSSH Starts SSH server for ssh tests
func StartSSHServerForSSH(publicKeys map[string]ssh.PublicKey) {
	done := make(chan bool, 1)
	go func(done chan<- bool) {
		sshHandler := func(s glssh.Session) {
			authorizedKey := ssh.MarshalAuthorizedKey(s.PublicKey())
			_, _ = io.WriteString(s, fmt.Sprintf("public key used by %s:\n", s.User()))
			_, _ = s.Write(authorizedKey)
			_, _ = io.WriteString(s, fmt.Sprintf("Command used %s:\n", s.Command()))
		}

		publicKeyOption := glssh.PublicKeyAuth(func(ctx glssh.Context, key glssh.PublicKey) bool {
			for _, pubk := range publicKeys {
				if glssh.KeysEqual(key, pubk) {
					return true
				}
			}
			return false // use glssh.KeysEqual() to compare against known keys
		})

		fmt.Println("starting ssh server for ssh tests on port 2222...")
		done <- true
		panic(glssh.ListenAndServe(":2222", sshHandler, publicKeyOption))
	}(done)
	<-done
}

// StartSSHServerForScp Starts SSH server for scp tests
func StartSSHServerForScp(publicKeys map[string]ssh.PublicKey) {
	done := make(chan bool, 1)
	go func(done chan<- bool) {
		scpHandler := func(s glssh.Session) {
			if s.PublicKey() != nil {
				authorizedKey := ssh.MarshalAuthorizedKey(s.PublicKey())
				_, _ = io.WriteString(s, fmt.Sprintf("public key used by %s:\n", s.User()))
				_, _ = s.Write(authorizedKey)
			}
			cmdline := s.Command()
			_, _ = io.WriteString(s, fmt.Sprintf("Command used %s:\n", cmdline))
			if len(cmdline) == 0 {
				_ = s.Close()
				return
			}
			// Handle scp
			rp := regexp.MustCompile("scp")
			if rp.MatchString(cmdline[0]) {
				cmd := exec.Command(cmdline[0], cmdline[1:]...)
				f, err := cmd.StdinPipe()
				if err != nil {
					_ = s.Exit(1)
					return
				}
				if err := cmd.Start(); err != nil {
					_ = f.Close()
					_ = s.Exit(1)
					return
				}
				_, _ = io.Copy(f, s)
				_ = f.Close()
				_ = s.Close()
				_ = cmd.Wait()
				return
			}
			_ = s.Exit(0)
		}

		publicKeyOption := glssh.PublicKeyAuth(func(ctx glssh.Context, key glssh.PublicKey) bool {
			for _, pubk := range publicKeys {
				if glssh.KeysEqual(key, pubk) {
					return true
				}
			}
			return false
		})

		ln, err := net.Listen("tcp", "127.0.0.1:2224")
		if err != nil {
			// Port 2224 is already bound (e.g. external gotestsshd process)
			done <- true
			return
		}
		srv := &glssh.Server{
			Addr:    "127.0.0.1:2224",
			Handler: scpHandler,
		}
		_ = srv.SetOption(publicKeyOption)
		done <- true
		_ = srv.Serve(ln)
	}(done)
	<-done
}
