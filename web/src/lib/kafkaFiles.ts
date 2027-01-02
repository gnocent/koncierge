// What the server writes for the tools of Kafka, said in the language of the screen: the name of the file of an account, and
// the words that stand for a password. Only where the server put them, since a name of account or a path may hold the same words.

/** The command with the name that the screen gives to the file of an account: the option that reads it, which comes before any name. */
export const fileNamed = (command: string, name: string) => command.replace('--add-config-file account.properties', () => `--add-config-file ${name}`);

const PASSWORD = /^(SCRAM-SHA-\d+=iterations=\d+,password=|ssl\.(?:trust|key)store\.password=|sasl\.jaas\.config=.* password=")<password>/gm;

/** A file to prepare, the words of the screen where a password goes. */
export const passwordSaid = (file: string, words: string) => file.replace(PASSWORD, (_, before: string) => before + words);
