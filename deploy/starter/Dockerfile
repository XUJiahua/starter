FROM scratch
COPY ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY starterd /starterd
COPY starteredge starteredge-artifact.json /usr/share/starter/agent/
COPY LICENSE /usr/share/licenses/gin-vue-admin/LICENSE
COPY THIRD-PARTY-GO-LICENSES.txt go-dependencies.json /usr/share/licenses/starter/
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/starterd"]
