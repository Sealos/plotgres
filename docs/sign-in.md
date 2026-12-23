# Sign-in providers

People can sign in with an account that they already have at Google, at Microsoft, or at any provider that speaks OpenID Connect or SAML 2.0, such as Keycloak or Okta. You set this up with environment variables. Nothing has to be entered in Plotgres.

**`PLOTGRES_PUBLIC_URL` is required**, because the provider sends people back to this address. [Add or change a setting](configuration.md#add-or-change-a-setting) says where to write the variables. With Kubernetes, use [the values of the chart](kubernetes.md#sign-in-providers).

If a setting is missing or wrong, Plotgres does not start, and the log says what to change. Administrators see what is set under **Settings**. Secrets are not shown there.

## Who can sign in

| Setting | Effect |
|---|---|
| `..._ALLOWED_DOMAINS` | Only people of these domains can sign in. Their email, if the provider verified it, connects them to their account |
| `PLOTGRES_MICROSOFT_TENANTS` | Only people of these directories can sign in, including their guests |
| `..._DEFAULT_ROLE` | People who have no account in Plotgres get one, as `viewer` or `editor`. Without it, only people whom an administrator added can sign in |

Nobody becomes an administrator in this way. An administrator can change the role of a person later.

**People who already have an account** are connected to it when they first sign in through a provider, if

- the provider says that it verified their email,
- the domain is in `..._ALLOWED_DOMAINS`,
- the email is the same as in Plotgres, and
- the account was never connected to any provider, and never deactivated.

**The email connects an account once.** From then on, Plotgres knows the person by the identifier that the provider gave them, and not by the email. So the name and the email in Plotgres stay as they are if they change at the provider.

**Everyone else** connects their account themselves: they sign in with their password, open their account, and choose **Connect**. The same is true after someone chose **Disconnect**. For a person who has no password, or to add a second provider, an administrator opens them under **Users** and chooses **Allow connecting by email**. Then the email connects the account once more. The button is there only if a provider that they are not connected to has the domain of their email in its list.

**Resetting a password disconnects the providers**, whether an administrator does it or the person with a link for a forgotten one, unless they decide otherwise. Someone else can have known the old password and connected a provider of their own. A change of the password in one's own account keeps them, and so does a link that an administrator makes for someone who has no password.

**Nobody can disconnect their own last way in**, not even as an administrator. Another administrator can. Someone who has no password and is connected to a provider cannot get a link for a forgotten password either: an administrator [makes one](security.md#users-and-passwords) if they need it.

### When an email address gets a new owner

Do not give the account of someone who left to the next person who has the address. If you do nothing and the account was never connected to a provider, it opens for the new owner of the address.

1. Open the old account under **Users**. Change its email, for example to `ada-old@example.com`, and choose **Deactivate**.
2. The new person signs in and gets an account of their own, if there is a `DEFAULT_ROLE`. Otherwise add them.

Do not choose **Allow connecting by email** or **Activate** for the old account instead.

### Trust in the provider

Listing a domain means that you trust the provider for it. Whoever administers the provider can then sign in as anyone who has an address there, including administrators of Plotgres.

## Google

1. Open the [Google Cloud console](https://console.cloud.google.com/), and choose or create a project.
2. Open **Google Auth Platform** and answer the questions about the app. For the audience, choose **Internal** if everyone is in your Google Workspace. Then Google itself lets nobody else in.
3. Open **Clients**, then **Create client**. The type is **Web application**.
4. Under **Authorized redirect URIs**, add your address with this path, exactly:

   ```text
   https://plotgres.example.com/sign-in/google/callback
   ```

5. Copy the client ID and the client secret. Google shows the secret only once.
6. Set the variables, and create the container again:

   ```text
   PLOTGRES_GOOGLE_CLIENT_ID=123-abc.apps.googleusercontent.com
   PLOTGRES_GOOGLE_CLIENT_SECRET=...
   PLOTGRES_GOOGLE_ALLOWED_DOMAINS=example.com
   PLOTGRES_GOOGLE_DEFAULT_ROLE=viewer
   ```

`PLOTGRES_GOOGLE_ALLOWED_DOMAINS` is the domain of your Google Workspace. Plotgres compares it with the organization that Google names for the account, not with the email: anyone can make a private Google account with an address of your domain. The domain of the email must be in the list as well, before it creates an account or connects someone to one.

Google names one domain for each account. It does not document which one that is for people of a secondary domain, so if your Workspace has several domains, list each one, and try it with a person of each.

Without this setting, every Google account can be connected, also private ones, but only by its owner in their account.

## Microsoft

This is for Microsoft Entra ID, which was called Azure Active Directory.

1. Open the [Microsoft Entra admin center](https://entra.microsoft.com/), then **App registrations**, then **New registration**.
2. For the account types, choose **Single tenant only**, with the name of your directory. It was called **Accounts in this organizational directory only** before. Choose several directories only if you want to list several tenants below.
3. Under **Redirect URI**, choose **Web** and enter your address with this path, exactly:

   ```text
   https://plotgres.example.com/sign-in/microsoft/callback
   ```

4. The overview then shows the **Application (client) ID** and the **Directory (tenant) ID**.
5. Open **Certificates & secrets**, then **New client secret**. Copy the **Value**, not the ID. It is shown only once. **The secret expires**, after 24 months at the latest: [see below](#when-the-client-secret-expires).
6. Tell Microsoft to say whether an email is verified. Open **Manifest**, and give `optionalClaims` this value. If it has claims already, add the two of `idToken`:

   ```json
   {
     "idToken": [
       { "name": "email", "essential": false },
       { "name": "xms_edov", "essential": false }
     ],
     "accessToken": [],
     "saml2Token": []
   }
   ```

7. Set the variables, and create the container again:

   ```text
   PLOTGRES_MICROSOFT_CLIENT_ID=00001111-aaaa-2222-bbbb-3333cccc4444
   PLOTGRES_MICROSOFT_CLIENT_SECRET=...
   PLOTGRES_MICROSOFT_TENANTS=aaaabbbb-0000-cccc-1111-dddd2222eeee
   PLOTGRES_MICROSOFT_ALLOWED_DOMAINS=example.com
   PLOTGRES_MICROSOFT_DEFAULT_ROLE=viewer
   ```

**Step 6 matters.** The email in an account of Microsoft can be any text that an administrator of a directory typed. Plotgres believes it only if Microsoft says, with `xms_edov`, that it is verified. Without step 6, nobody can sign in if `PLOTGRES_MICROSOFT_ALLOWED_DOMAINS` is set. If it is not set, nobody gets a new account, and people have to connect their account themselves.

**Set `PLOTGRES_MICROSOFT_ALLOWED_DOMAINS` to the domains of your organization.** Guests of a directory count as its people. Microsoft also calls their email verified if they use a personal account, an account of Google, or a code that is sent to their address, so it can be of any domain.

| | With the domains | Without |
|---|---|---|
| Someone who has an account in Plotgres | The email connects them, once | They sign in with their password and connect it themselves |
| Someone new | Gets an account, if there is a `DEFAULT_ROLE` | The same, and so does every guest whose email is verified |
| Someone with another domain, such as a guest | Refused | As above |

- `PLOTGRES_MICROSOFT_TENANTS` can have several directory IDs, separated by commas. The names `common` and `organizations`, which mean every organization in the world, are refused.
- Personal accounts, such as those of outlook.com, are refused. To allow them, add `consumers` to the list, and choose account types with personal accounts in step 2. They can only be connected by their owner, and never create an account in Plotgres. The list of domains does not apply to them.
- Do not replace the app registration by a new one without need. Microsoft gives people another identifier for each app, so everyone would have to be connected again.
- The national clouds of Microsoft, such as the one of the US government, are not supported.

### When the client secret expires

Nobody can sign in with Microsoft any more. The page says that the provider does not answer as expected, and the log has `invalid_client`. Microsoft does not always send a reminder, so write the date in your calendar.

1. Create a new secret under **Certificates & secrets** before the old one expires. Both work until then.
2. Change `PLOTGRES_MICROSOFT_CLIENT_SECRET`, or the file, and create the container again. People stay signed in.
3. Delete the old secret.

## Any other provider

Register Plotgres as a confidential web application with the authorization code flow, and this redirect address:

```text
https://plotgres.example.com/sign-in/oidc/callback
```

```text
PLOTGRES_OIDC_ISSUER=https://login.example.com/realms/example
PLOTGRES_OIDC_CLIENT_ID=plotgres
PLOTGRES_OIDC_CLIENT_SECRET=...
PLOTGRES_OIDC_NAME=Example Inc.
PLOTGRES_OIDC_ALLOWED_DOMAINS=example.com
PLOTGRES_OIDC_DEFAULT_ROLE=viewer
```

- **The issuer** is the address that the provider calls itself, to the last slash. It is the `issuer` in the document at that address with `/.well-known/openid-configuration` at the end. For Keycloak it is `https://<host>/realms/<realm>`, and for Okta `https://<name>.okta.com`.
- **Do not change the issuer without preparing it**, also not by renaming the realm or moving the provider to another host. Plotgres knows people by the issuer, so it takes them for new ones, and the email does not connect them again. Turn passwords on first and check that an administrator can sign in with one. After the change, people connect the provider again in their account, or an administrator allows it by email.
- **The name** is on the button, after "Sign in with".
- **Client authentication** at the provider must be `client_secret_basic`, which is often called "Basic" and is usually the default. Plotgres uses `client_secret_post` only if the provider supports nothing else of the two.
- **The domains** are compared with the email of the person, whose claim `email_verified` must be true, in the ID token or in the answer of UserInfo. A subdomain is another domain. In Keycloak, the email of a user is verified only after they confirmed it, or when an administrator turned on **Email verified**. If people can change their own email at the provider, it must verify the new one.
- Google and Microsoft have settings of their own, so their addresses are refused here.
- The issuer needs `https://`. `http://` works only for `localhost` and names that end in `.localhost`, for tests.
- If the certificate of the provider is from an authority of your own, put the certificate of that authority into a folder, add the folder to the container as a volume, and set `SSL_CERT_DIR` to its path.

## SAML

Use this only if your provider has no OpenID Connect, which is simpler and has fewer ways to go wrong. The rules for people, domains and roles are the same.

Register Plotgres at the provider with these two values, or with its metadata, which has both. Administrators also see them under **Settings**.

| What providers call it | Value |
|---|---|
| ACS URL, reply URL, single sign-on URL | `https://plotgres.example.com/api/sign-in/saml/acs` |
| Entity ID, identifier, audience | `https://plotgres.example.com/api/sign-in/saml/metadata`, or your `PLOTGRES_SAML_ENTITY_ID` |
| Metadata | `https://plotgres.example.com/api/sign-in/saml/metadata` |

```text
PLOTGRES_SAML_METADATA_URL=https://login.example.com/saml/metadata
PLOTGRES_SAML_NAME=Example Inc.
PLOTGRES_SAML_EMAIL_ATTRIBUTE=email
PLOTGRES_SAML_NAME_ATTRIBUTE=name
PLOTGRES_SAML_ALLOWED_DOMAINS=example.com
PLOTGRES_SAML_DEFAULT_ROLE=viewer
```

- **The metadata** of the provider says where people sign in, and which certificates it signs with. Plotgres trusts it, so its address needs `https://`. If the provider has only a file, set `PLOTGRES_SAML_METADATA_FILE` to its path in the container. The file must describe one provider.
- **The attributes** are the exact names that the provider sends, not the friendly names. If one is missing, the log lists the names that arrived.
- **None of these settings is secret.** Plotgres needs no key for SAML.
- **People always start at Plotgres.** A tile or link at the provider that signs people in directly does not work. Let it lead to `https://plotgres.example.com/sign-in/saml` instead.

### Who someone is

Plotgres must know people again, also after their name or email changed. It uses the `NameID` if its format is persistent, and asks the provider for one. If yours cannot send that, name an attribute in `PLOTGRES_SAML_ID_ATTRIBUTE` that never changes and is never given to someone else, such as the number of the account or of the employee.

Refused are

- a transient `NameID`, which is another one at each sign-in,
- an email or a user name as the `NameID`, also if it is called persistent. The next person with the address would get the account.
- an attribute with an `@` in its value, for the same reason. The attributes `subject-id`, `pairwise-id` and `eduPersonUniqueId` of universities are accepted.

Decide this before people sign in. If you change it later, or the entity ID of the provider changes, Plotgres takes everyone for someone new, and their email does not connect them again: [see above](#who-can-sign-in).

### Whether an email is verified

SAML has no way to say it. With `PLOTGRES_SAML_ALLOWED_DOMAINS`, you say that the provider sends only correct addresses of these domains. **Do not set it if people can enter their own email at the provider without a check.** Someone could enter the address of an administrator of Plotgres. If the provider can send an attribute `email_verified`, Plotgres refuses everyone for whom it is not `true`.

### When the certificate changes

If the metadata has an address, there is nothing to do. Plotgres reads it every hour, and also when a signature does not fit. It accepts all certificates in it, so nobody notices the change if the provider lists the new one beside the old one.

With a file, replace the file. It can have both certificates. Plotgres reads it again in the same way, without a restart.

A certificate that has expired is refused.

Metadata can say until when it is valid. After that, nobody can sign in with this provider until Plotgres gets new metadata. Everything else goes on, also passwords. **Settings** and the log say it. With a file, replace it in time.

### Keycloak

These settings were tried with Keycloak 26.8.4.

1. Open your realm, then **Clients**, then **Create client**. The type is **SAML**. The **Client ID** is the entity ID of Plotgres, `https://plotgres.example.com/api/sign-in/saml/metadata`.
2. As the only **Valid redirect URI**, and as **Master SAML Processing URL**, enter `https://plotgres.example.com/api/sign-in/saml/acs`. Save.
3. In the client under **Settings**, set **Name ID format** to **persistent**. Leave **Sign documents** on. Under **Keys**, turn off **Client signature required**.
4. Under **Client scopes**, open the scope that ends in **-dedicated**, and add these mappers:

   | Mapper | Property | SAML attribute name |
   |---|---|---|
   | User Property | `email` | `email` |
   | User Property | `emailVerified` | `email_verified` |
   | User Property | `firstName` | `name` |

5. Set the variables:

   ```text
   PLOTGRES_SAML_METADATA_URL=https://login.example.com/realms/example/protocol/saml/descriptor
   PLOTGRES_SAML_NAME=Example Inc.
   PLOTGRES_SAML_ALLOWED_DOMAINS=example.com
   PLOTGRES_SAML_DEFAULT_ROLE=viewer
   ```

The mapper for `emailVerified` matters if people can change their own email.

### Okta

This is from the documentation of Okta. It was not tried with a real account, so check who you are after the first sign-in.

1. In the Admin Console, open **Applications**, then **Create App Integration**, and choose **SAML 2.0**.
2. **Single sign-on URL** is the ACS URL of Plotgres, also for the recipient and the destination. **Audience URI (SP Entity ID)** is the entity ID.
3. Add these attribute statements. The first one is the ID of the user in Okta, because the application username is usually an email, also with the format persistent.

   | Name | Value |
   |---|---|
   | `id` | `user.getInternalProperty("id")` |
   | `email` | `user.email` |
   | `name` | `user.displayName` |

4. Open **Sign On** and copy the metadata URL.

```text
PLOTGRES_SAML_METADATA_URL=https://example.okta.com/app/EXAMPLE/sso/saml/metadata
PLOTGRES_SAML_NAME=Okta
PLOTGRES_SAML_ID_ATTRIBUTE=id
PLOTGRES_SAML_ALLOWED_DOMAINS=example.com
PLOTGRES_SAML_DEFAULT_ROLE=viewer
```

### Microsoft Entra ID

[Microsoft with OpenID Connect](#microsoft) is the better choice: there, Microsoft says whether an email is verified. This is from the documentation of Microsoft and was not tried with a real directory.

1. In the Microsoft Entra admin center, open **Enterprise apps**, create an application of your own, and choose **SAML** under **Single sign-on**.
2. **Identifier (Entity ID)** and **Reply URL (Assertion Consumer Service URL)** are the two values from above.
3. Leave **Attributes & Claims** as they are. The email must come from `user.mail`.
4. Copy the **App Federation Metadata Url**.

```text
PLOTGRES_SAML_METADATA_URL=https://login.microsoftonline.com/TENANT/federationmetadata/2007-06/federationmetadata.xml?appid=APPLICATION
PLOTGRES_SAML_NAME=Microsoft
PLOTGRES_SAML_ID_ATTRIBUTE=http://schemas.microsoft.com/identity/claims/objectidentifier
PLOTGRES_SAML_EMAIL_ATTRIBUTE=http://schemas.xmlsoap.org/ws/2005/05/identity/claims/emailaddress
PLOTGRES_SAML_NAME_ATTRIBUTE=http://schemas.microsoft.com/identity/claims/displayname
PLOTGRES_SAML_ALLOWED_DOMAINS=example.com
PLOTGRES_SAML_DEFAULT_ROLE=viewer
```

Do not add groups to the claims, or the answer can be too large.

### What is not supported

Sign-in that starts at the provider, signed requests, encrypted assertions, signatures with SHA-1 or with ECDSA, keys of RSA below 2,048 bits, and signing out at both places. Turn off encryption and the signature of requests at the provider.

## Turn off passwords

With `PLOTGRES_PASSWORD_SIGN_IN=false`, people can sign in only through a provider. Passwords stay stored, but do not work, and there are no links to choose one, also not [by email](configuration.md#email). An invitation by email then says how to sign in. Someone who has not signed in yet can get it again: open them under **Users** and choose **Send an invitation**.

You can add a user only if a provider has the domain of their email in its list, because nothing else would let them in. So one of the `ALLOWED_DOMAINS` settings has to be set.

Do it in this order:

1. Set up the provider, and leave passwords on.
2. As an administrator, sign out, and sign in through the provider. Check under **Users** that you are still an administrator.
3. Do the same with a second administrator.
4. Set `PLOTGRES_PASSWORD_SIGN_IN` to `false`, and create the container again.

Someone who was disconnected or deactivated before cannot connect themselves without a password. Choose **Allow connecting by email** for them.

A new Plotgres is set up as always, with the token from the log and a password. The administrator needs the email that they have at the provider.

### If no administrator can sign in

For example because the provider is down or its secret expired. Whoever can change the settings of the server can always get back in:

1. Remove `PLOTGRES_PASSWORD_SIGN_IN`, and create the container again. The passwords from before work again.
2. If no administrator has a password or knows it, make a link for one of them. With Compose:

   ```sh
   docker compose exec plotgres /plotgres password-link ada@example.com
   ```

   With `docker run`, write `docker exec plotgres` in place of `docker compose exec plotgres`, and with Kubernetes `kubectl --namespace plotgres exec deployment/plotgres --`. Without Docker, see [the service](installation.md#install-the-service).

The command prints a link that works once and for 24 hours. The old password stops working, and that administrator is signed out everywhere. It also disconnects their providers and names them, because someone else can have connected them. They can connect them again afterwards. It works only for active administrators, and the audit log has it.

## Sessions go on when settings change

If you remove a provider, a domain or a tenant, or turn off passwords, nobody new gets in that way. Whoever is signed in stays so, for up to 30 days. To end that at once, open the person under **Users** and choose **End all sessions**.

## What happens when someone leaves

Someone who was removed at the provider cannot sign in again, but a session that is open goes on, for up to 30 days. **Deactivate** the person in Plotgres to sign them out at once.

Signing out of Plotgres does not sign out at the provider.

## If it does not work

The page says what the person can do. The log of Plotgres says the rest, in the entry `sign-in through a provider failed` or `sign-in through a provider refused`, with the same `request_id` as on the page.

| Message or entry | Reason |
|---|---|
| The provider shows an error about the redirect address | It is not registered exactly as Plotgres sends it. Compare it with the one under **Settings** |
| "This sign-in did not start in this browser" | More than 10 minutes passed, cookies are blocked, or the page was opened at another address than `PLOTGRES_PUBLIC_URL` |
| "No account in Plotgres is connected to you" | There is no `DEFAULT_ROLE` and nobody added this email, the provider did not verify the email, or its domain is not in the list for Google |
| "This account cannot be used here" | The account is not in the domains or tenants of the settings, or the provider does not say that its email is verified. The log says which |
| "Your account in Plotgres is connected to someone else" | The person was created again at the provider, or the address belongs to someone else now. If it is the same person, an administrator disconnects the old one, and the person connects again [as described above](#who-can-sign-in). If not, see [When an email address gets a new owner](#when-an-email-address-gets-a-new-owner) |
| "You are signed out, so nothing was connected" | The session ended while the person was at the provider. They sign in and choose **Connect** again |
| "There is an account in Plotgres with your email, but it is not connected to you" | The email alone does not open this account: it was connected or deactivated before, or there is no list of domains for Microsoft |
| "The provider did not confirm who you are" | The log says what is wrong with the answer. For SAML, this is often an entity ID that differs, a `NameID` that is [not accepted](#who-someone-is), or a clock of the provider that is more than 3 minutes ahead or 90 seconds behind |
| "The provider did not let you continue, or you cancelled" | The person cancelled, could not sign in at the provider, or may not use Plotgres there. SAML calls this `AuthnFailed` or `RequestDenied` |
| "The provider refused the request of Plotgres" | Only for SAML. The entry has the status codes of the provider, and the log of the provider usually says more. `InvalidNameIDPolicy` means that it has no persistent `NameID`: [name an attribute](#who-someone-is). `Requester` alone often means that Plotgres is not registered with its entity ID or ACS URL, or that the provider wants signed requests. `Responder` alone is a fault of the provider |
| "The answer of the provider is too large", "cannot be read" or "took too long to arrive" | Only for SAML. Too large is usually a person with many groups: do not send them. For the others, try again |
| `metadata of the provider` in the log | The address does not answer, or is that of a page. Open it in a browser: it must be XML that starts with `EntityDescriptor`. `valid only until` means that the metadata has expired |
| `invalid_client` in the log | The client ID or the secret is wrong, the secret expired, or the client is registered for another authentication method than the entry names |

Plotgres connects to the provider itself, on port 443, and not through an HTTP proxy. The hosts are `accounts.google.com`, `oauth2.googleapis.com` and `www.googleapis.com` for Google, `login.microsoftonline.com` for Microsoft, that of the issuer, and that of `PLOTGRES_SAML_METADATA_URL`. They do not have to be in `PLOTGRES_ALLOWED_HOSTS`. If another provider uses more hosts than that of its issuer, add those to the list, if you have one.

[ADR 13](adr/0013-sign-in-providers.md) has the reasons for these rules, and [ADR 20](adr/0020-saml.md) those for SAML.
