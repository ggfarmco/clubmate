#!/bin/sh
# From the repository root. No published ports or external container network.
set -eu
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
arch=$(docker version --format '{{.Server.Arch}}')
GOTOOLCHAIN=local GOPROXY=off GOOS=linux GOARCH="$arch" CGO_ENABLED=0 go test -c -o "$work/remote.test" ./plugins/remote
cp deploy/proxy/Caddyfile deploy/proxy/nginx.conf "$work"
(
 cd "$work"
 openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -days 1 \
    -subj /CN=LoopbackCA -keyout ca.key -out ca.crt
 openssl req -new -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes \
    -subj /CN=localhost -keyout edge.key -out edge.csr
 echo 'subjectAltName=IP:127.0.0.1' > san
 openssl x509 -req -in edge.csr -CA ca.crt -CAkey ca.key -CAcreateserial \
    -extfile san -days 1 -out edge.crt
 rm ca.key
)
for image in caddy:2-alpine nginx:alpine; do
 echo "$image"
 COPYFILE_DISABLE=1 tar -C "$work" -cf - . | docker run --pull=never -i --rm --network none --entrypoint sh "$image" -ec '
   mkdir /edge
   tar -xf - -C /edge
   cp /edge/*.crt /edge/edge.key /tmp/
   if command -v caddy >/dev/null; then
     caddy start --config /edge/Caddyfile
   else
     nginx -c /edge/nginx.conf
   fi
   CM_EDGE_TEST=1 /edge/remote.test -test.run "^TestLoopbackHTTPS$" -test.v -test.timeout 60s'
done
