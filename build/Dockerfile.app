FROM alpine:3.22
RUN addgroup -S tianfa && adduser -S -G tianfa tianfa \
 && apk add --no-cache docker-cli ca-certificates \
 && mkdir -p /var/lib/tianfa /app/skills /run/tianfa-browser \
 && chown -R tianfa:tianfa /var/lib/tianfa /app /run/tianfa-browser
WORKDIR /app
COPY build/tianfa-server-linux /usr/local/bin/tianfa-server
COPY build/tianfa-egressd-linux /usr/local/bin/tianfa-egressd
USER tianfa
EXPOSE 8080 8081
ENTRYPOINT ["tianfa-server"]
