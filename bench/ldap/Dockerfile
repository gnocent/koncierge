# OpenLDAP du banc Koncierge (tests d'authentification, usage local seulement) :
# le paquet slapd de Debian sur l'image officielle, sans image tierce.
# Adapté de ES.Topo/testenv/ldap.
FROM debian:trixie-slim
RUN apt-get update \
 && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends slapd ldap-utils \
 && rm -rf /var/lib/apt/lists/* /var/lib/ldap/* /etc/ldap/slapd.d
COPY slapd.conf data.ldif entrypoint.sh /banc/
EXPOSE 389
ENTRYPOINT ["/bin/sh", "/banc/entrypoint.sh"]
