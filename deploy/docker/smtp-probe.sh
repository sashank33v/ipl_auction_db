#!/usr/bin/env bash
# Read-only SMTP protocol check from the running isolated core container.
set -Eeuo pipefail
cd "$(dirname "$0")/../.."
container=arena-f12-local-core-1
[[ "$(docker inspect -f '{{index .Config.Labels "com.docker.compose.project"}}' "$container")" == arena-f12-local ]]
[[ "$(docker inspect -f '{{.State.Running}}' "$container")" == true ]]
tmp=$(mktemp -d)
remote="/tmp/arena-smtp-probe-$(basename "$tmp")"
cleanup() { docker exec "$container" rm -f "$remote" >/dev/null 2>&1 || true; rm -rf "$tmp"; }
trap cleanup EXIT
cat > "$tmp/main.go" <<'GO'
package main
import (
 "crypto/tls"
 "crypto/x509"
 "errors"
 "fmt"
 "net"
 "net/smtp"
 "net/textproto"
 "os"
 "time"
)
func fail(stage string, err error) {
 var reply *textproto.Error
 var ne net.Error
 var cert *tls.CertificateVerificationError
 var unknown x509.UnknownAuthorityError
 switch {
 case errors.As(err,&reply): fmt.Printf("FAIL %s: SMTP status %d (response text omitted)\n",stage,reply.Code)
 case errors.As(err,&cert),errors.As(err,&unknown): fmt.Printf("FAIL %s: TLS certificate verification\n",stage)
 case errors.As(err,&ne) && ne.Timeout(): fmt.Printf("FAIL %s: network timeout\n",stage)
 default: fmt.Printf("FAIL %s: %T (details omitted)\n",stage,err)
 }
 os.Exit(1)
}
func main(){
 h,p,u,pw,from,mode:=os.Getenv("ARENA_SMTP_HOST"),os.Getenv("ARENA_SMTP_PORT"),os.Getenv("ARENA_SMTP_USER"),os.Getenv("ARENA_SMTP_PASSWORD"),os.Getenv("ARENA_SMTP_FROM"),os.Getenv("ARENA_SMTP_TLS")
 if h==""||p==""||u==""||pw==""||from==""||(mode!="starttls"&&mode!="implicit"){fmt.Println("FAIL SMTP configuration missing or invalid");os.Exit(1)}
 fmt.Printf("PASS configuration present; port=%s mode=%s\n",p,mode)
 if u==from {fmt.Println("PASS SMTP user and sender match")} else {fmt.Println("INFO SMTP user and sender differ; verify authorized alias")}
 conn,e:=net.DialTimeout("tcp",net.JoinHostPort(h,p),8*time.Second);if e!=nil{fail("TCP connect",e)};defer conn.Close()
 _=conn.SetDeadline(time.Now().Add(20*time.Second));fmt.Println("PASS TCP connection")
 cfg:=&tls.Config{ServerName:h,MinVersion:tls.VersionTLS12}
 if mode=="implicit"{tc:=tls.Client(conn,cfg);if e=tc.Handshake();e!=nil{fail("implicit TLS",e)};conn=tc}
 c,e:=smtp.NewClient(conn,h);if e!=nil{fail("SMTP greeting",e)};defer c.Close()
 if mode=="starttls"{if ok,_:=c.Extension("STARTTLS");!ok{fmt.Println("FAIL STARTTLS not offered");os.Exit(1)};if e=c.StartTLS(cfg);e!=nil{fail("STARTTLS",e)}}
 if _,ok:=c.TLSConnectionState();!ok{fmt.Println("FAIL TLS required");os.Exit(1)};fmt.Println("PASS certificate-validated TLS")
 if e=c.Auth(smtp.PlainAuth("",u,pw,h));e!=nil{fail("SMTP authentication",e)};fmt.Println("PASS SMTP authentication")
 if e=c.Mail(from);e!=nil{fail("MAIL FROM",e)};fmt.Println("PASS SMTP sender accepted")
 if e=c.Reset();e!=nil{fail("RSET",e)}
 if e=c.Quit();e!=nil{fail("QUIT",e)}
 fmt.Println("PASS SMTP protocol check; no email sent; no credentials printed")
}
GO
CGO_ENABLED=0 go build -o "$tmp/probe" "$tmp/main.go"
docker cp "$tmp/probe" "$container:$remote" >/dev/null
docker exec "$container" "$remote"
