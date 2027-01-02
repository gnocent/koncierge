// What the server writes for the tools of Kafka, in the language of the screen: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { fileNamed, passwordSaid } from '../src/lib/kafkaFiles.ts';

const said = (file: string) => passwordSaid(file, '<le mot de passe>');

test('the file of an account takes the name that the screen gives it, never the account', () => {
  const command = (name: string) => `kafka-configs.sh --bootstrap-server k:9092 --command-config admin.properties \\\n  --alter --add-config-file account.properties \\\n  --entity-type users --entity-name ${name}`;
  assert.equal(fileNamed(command('koncierge'), 'compte.properties'), command('koncierge').replace('account.', 'compte.'));
  const odd = "'--add-config-file account.properties'";
  assert.ok(fileNamed(command(odd), 'compte.properties').endsWith(odd));
  assert.ok(fileNamed(command('account.properties'), 'compte.properties').endsWith('--entity-name account.properties'));
});

test('the words that stand for a password are said where the password goes', () => {
  assert.equal(said('SCRAM-SHA-512=iterations=8192,password=<password>'), 'SCRAM-SHA-512=iterations=8192,password=<le mot de passe>');
  assert.equal(
    said('security.protocol=SASL_SSL\nsasl.jaas.config=org.apache.kafka.common.security.scram.ScramLoginModule required username="kc" password="<password>";\nssl.truststore.password=<password>\nssl.keystore.password=<password>'),
    'security.protocol=SASL_SSL\nsasl.jaas.config=org.apache.kafka.common.security.scram.ScramLoginModule required username="kc" password="<le mot de passe>";\nssl.truststore.password=<le mot de passe>\nssl.keystore.password=<le mot de passe>',
  );
});

test('a name or a path that holds the same words stays as it is', () => {
  assert.equal(said('ssl.truststore.location=/s/password=<password>'), 'ssl.truststore.location=/s/password=<password>');
  assert.equal(said('sasl.jaas.config=x required username="<password>" password="<password>";'), 'sasl.jaas.config=x required username="<password>" password="<le mot de passe>";');
});
