#!/bin/sh
# Au premier lancement, hache les mots de passe de test ({SSHA}, comme un vrai
# annuaire) et charge les données ; puis lance slapd au premier plan. Après un
# arrêt, la base est déjà là et la recharger échouerait.
set -eu
mkdir -p /var/lib/ldap
if [ ! -s /var/lib/ldap/data.mdb ]; then
  cp /banc/data.ldif /tmp/data.ldif
  for pw in koncierge-banc alice-banc bob-banc; do
    h=$(slappasswd -s "$pw")
    sed -i "s|@$pw@|$h|" /tmp/data.ldif
  done
  slapadd -f /banc/slapd.conf -l /tmp/data.ldif
fi
exec slapd -f /banc/slapd.conf -h "ldap:///" -d stats
