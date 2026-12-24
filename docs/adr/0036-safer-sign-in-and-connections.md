# 36. Second factor, SSH tunnels and client certificates

Status: accepted

## Context

A password that leaks opens an account of Plotgres, and with it the databases behind it. Many databases can be reached only through an SSH server, and some want a certificate from whoever connects. All three handle secrets, so the rules matter more than the features.

## Decision

### Second factor

**A code of an authenticator app**, as in RFC 6238: SHA-1, six digits, 30 seconds, because every app knows these. The codes before and after the present one count too, for clocks that are a little wrong. It is about 20 lines on top of `crypto/hmac`, with the test values of the RFC.

**Only for passwords.** People who sign in through a provider are not asked, because the provider decides how it checks them. Someone who has both ways is asked only with the password.

**No half session.** The sign-in sends email, password and code together. Without the code, a right password is answered with `second_factor_required`, and the page sends everything again. So there is no state between the two steps that could be stolen or forgotten, and no route has to know of it. That a password is right can be seen from this answer, as with every second factor. A wrong password gets the same answer as before, whether the account has a second factor or not.

**Setting one up** needs the password, and a code if there is one already. The server makes the secret and hands it over in an encrypted ticket for 15 minutes, which belongs to the user and to their present password. Nothing is stored until a code proves that the app has the secret.

**The secret** is stored encrypted with the encryption key, bound to the user. Someone who can write to the database cannot give the secret of one account to another. After a change of the key, the next sign-in encrypts it again.

**A code works once.** The period of the last code is stored, and only later ones count. Two sign-ins at the same time wait for each other at the row of the user. Someone who signs in and is asked again a moment later, for example to allow an application, often enters the same code. With a session, the answer says that it was used, and it is neither counted as a wrong code nor in the activity log. At the sign-in it is a wrong code like every other: the answer must not say that it was right, and somebody else can have seen it.

**Attempts are counted for each user in the database**, besides the limits of ADR 7. Only someone who knows the password gets this far, so stopping them cannot lock out a stranger's victim. From the fifth wrong code in a row, each one stops further codes, first for a minute, then twice as long each time, up to an hour. That leaves about 24 guesses a day, each with a chance of 3 in a million. Every wrong code is in the activity log, with a sentence of its own, because it means that somebody has the password. So is each right password without a code, which is also the first step of every sign-in with a second factor: without a sign-in after it, somebody went no further.

**Ten recovery codes** of 80 random bits, shown once and stored as SHA-256 hashes. They are too long to guess, so they also work while codes of the app are stopped, and need no slow hash. Each works once. New ones come only with a new second factor, which is one part less.

**Sessions and tokens.** Setting up or removing a second factor ends every other session of the person. Access tokens go on: a program cannot enter a code, each token has rights and an end of its own, and the account page lists them. Making a token, connecting a provider, allowing an application ([ADR 34](0034-sign-in-for-applications.md)), or making a key for another site ([ADR 40](0040-signed-embedding.md)) needs the password and a code: all are ways in that never ask for one, so a stolen session and the password must not be enough. The rule is for what lets somebody in later without a sign-in, whoever they are. So it is not for a public link, which shows one dashboard that is public, nor for the signing secret of a webhook, which proves to others that a message is from Plotgres and opens nothing here, nor for the key with which a database checks who runs a query ([ADR 44](0044-firm-row-level-security.md)). The QR code is made in the browser by `uqr`, which has 27 kB, no dependencies, and is loaded only for this.

**Requiring it** is a switch for administrators, or `PLOTGRES_REQUIRE_SECOND_FACTOR`, which then decides alone. Someone without one sets it up during the next sign-in, before they get a session. Each session remembers whether it was started with only a password. These end when it becomes required, and at every start and once an hour while it is, so that the variable has the same effect as the switch. An administrator who signs in with a password has to have a second factor before they can turn the switch on.

**The way back.** An administrator can reset the second factor of someone else, which ends their sessions and is in the activity log. For the last administrator, `plotgres password-link` also removes it. Whoever can run that command controls the server anyway. A link for a new password never removes it, so somebody who reads the email of a person does not get in.

What an attacker could try:

| Attempt | Why it fails |
|---|---|
| Use a password that leaked | The code is missing. The wrong codes are in the activity log |
| Guess codes from many addresses at once | The count is for the user, in the database, under a lock |
| Use a code again that they saw | Its period is used |
| Set up a second factor with a stolen session | It needs the password |
| Read or copy the database | The secrets are encrypted, and the recovery codes are hashes of long random values |
| Exchange their own row with that of another user | The secret is bound to the user |
| Take over an account that has none yet, with its password | This works. Requiring it early leaves fewer of these, and the activity log shows it |
| Relay a code from a false page at once | This works, as with every code that people type. Only passkeys or a provider prevent it |

### SSH tunnel

**Plotgres speaks SSH itself**, with `golang.org/x/crypto/ssh`, from a module that is already there. With all the code of this decision, the binary grows by 0.6 MB, from 17.5 to 18.1 MB without the web app. The image has no `ssh` program, and running one would mean files with keys and command lines.

**Only a private key signs in.** No passwords of SSH, no agent, no jump over several servers. A passphrase is used once, when the key is entered. After that the key is stored without it, encrypted with the encryption key: a passphrase next to its key protects nothing.

**The key of the host is part of the connection.** Without it there is no connection, and Plotgres never adds or replaces one by itself. The form can read the key from the server, shows its fingerprint and says how to compare it. Only the algorithm of the stored key is offered, so a server cannot answer with another kind of key. SHA-1 signatures and other old algorithms are off.

**Secrets are bound to where they are used**, as in ADR 6. The password of the database is also bound to the SSH host, port, user and key of the host, because a different tunnel can lead the same name to another server. The SSH key is bound to these four. Changing one means entering the secret again.

**The address policy** of ADR 8 covers both ends:

- The SSH host is resolved and checked like every host, and the checked address is dialled.
- The SSH server connects to the database, and resolves its name. An address is checked by the same rules. For a name, Plotgres cannot know the address. With `PLOTGRES_ALLOWED_HOSTS`, the name itself has to be in the list: a network does not count for it. Names that end in a number, such as `2852039166` or `0xa9fea9fe`, are refused, because many systems read them as addresses.
- So without a list, an administrator can reach what the SSH server can. The account at the SSH server should be allowed only this destination (`PermitOpen` or `permitopen=`). The guide shows it.

**One tunnel for all sessions with the same settings**, key included. Someone who tests a wrong key therefore never gets through on a tunnel that another key opened. A tunnel closes with its last session, so the limits and the idle time of sessions are also those of tunnels, and there is no second clock. If it breaks, its sessions break too, and the next query opens a new one, as after a restart of the database. A question every 15 seconds finds a tunnel that is dead. It closes only if nothing at all arrived for twice that time: behind a large result on a slow line, the answer can be late.

**A server that does not let go of a closed session** gets no new ones through that tunnel. The next query opens another tunnel, and the old one closes with its last session.

**Each session has a pipe of its own between PostgreSQL's protocol and the tunnel**, because channels of SSH know no time limits, on which cancelling and every limit of queries depend. Requests to cancel take the same tunnel.

**TLS stays as it is**, inside the tunnel, and verifies the name of the database.

What an attacker could try:

| Attempt | Why it fails |
|---|---|
| Pretend to be the SSH server | The key of the host differs. The connection fails with a message that says so |
| Send the password elsewhere by changing the tunnel in the database or the form | It is bound to the tunnel |
| Reach the metadata service of a cloud through the tunnel | Addresses are checked, also in unusual forms. A name of their own that leads there gets through, if there is no list. PostgreSQL's protocol then gets no useful answer, and `PermitOpen` stops it |
| Read a key through the API | It returns only whether there is one |
| Keep memory or connections with a slow or hostile SSH server | Connecting takes at most 10 seconds, a session has one window of 2 MB, and the limits of queries apply |

### Client certificates

**A certificate and its key for each connection**, in PEM form, for `require`, `verify-ca` and `verify-full`. They are always entered together and have to fit. Many files have both, and the certificate is stored and shown as it is, so the field for it takes nothing but certificates, and stores only those parts of what was entered. The CA certificate takes nothing else either. The key is stored encrypted, bound to the certificate and to everything that the password is bound to. The certificate is public and is shown again.

**The key must not have a passphrase.** The standard library cannot read encrypted PKCS #8 keys. The message says how to remove it.

**An expired certificate** fails before connecting, with its date. The form shows until when it is valid. One that the database refuses has a message of its own: with TLS 1.3, that answer comes only after the handshake and would otherwise look like a lost connection.

**Public tables.** [ADR 28](0028-public-tables.md) marks tables that public links use, also through another connection to the same database. `localhost` behind a tunnel counts as the SSH host. If the names still differ, and the port and the name of the database are the same, nobody can tell whether it is one database. Then its tables show that they may be public, and why.

## Alternatives

- **Passkeys**: safer against false pages, but they need a fixed address with TLS, which many small installations do not have. They can be added later, beside the codes.
- **Codes by email**: whoever reads the email can already ask for a new password.
- **A session with fewer rights until the code is there**: every route would have to know it, and one that forgets is a hole.
- **An SSH connection for each session**: simpler, but opening a dashboard would start several at once, and SSH servers drop these (`MaxStartups`).
- **Accepting the first key of a host by itself**: convenient, and exactly the moment that an attacker needs.
- **Asking the SSH server for the address of a name first**: SSH has no such request.
- **Deadlines that close the channel**: a deadline that is taken back in time would still have ended the session.

## Consequences

- Losing the encryption key also means entering SSH and client keys again, and resetting every second factor.
- Whoever has the password of an account without a second factor can add theirs. An administrator resets it.
- `postgres_fdw` does not use these tunnels: there, one database server connects to the other. The help says so.
