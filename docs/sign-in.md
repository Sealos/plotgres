# Sign-in providers

People can sign in with an account that they already have at Google, at Microsoft, or at any provider that speaks OpenID Connect, such as Keycloak or Okta. You set this up with environment variables. Nothing has to be entered in Plotgres.

**`PLOTGRES_PUBLIC_URL` is required**, because the provider sends people back to this address. [Add or change a setting](configuration.md#add-or-change-a-setting) says where to write the variables. With Kubernetes, use [the values of the chart](kubernetes.md#sign-in-providers).

If a setting is missing or wrong, Plotgres does not start, and the log says what to change. Administrators see what is set under **Users**, then **Sign-in**. Secrets are not shown there.

## Who can sign in

| Setting | Effect |
|---|---|
| `..._ALLOWED_DOMAINS`, or `PLOTGRES_MICROSOFT_TENANTS` | Only people of these organizations can sign in. The provider may also vouch for their email |
| `..._DEFAULT_ROLE` | People who have no account in Plotgres get one, as `viewer` or `editor`. Without it, only people whom an administrator added can sign in |

Nobody becomes an administrator in this way. An administrator can change the role of a person later.

**People who already have an account** are connected to it when they first sign in through the provider, if

- the provider says that it verified their email,
- the organization is in the setting above, and
- the email is the same as in Plotgres.

From then on, Plotgres knows them by the identifier that the provider gave them, and not by the email. So the name and the email in Plotgres stay as they are if they change at the provider. If someone else gets the email address later, they do not get the account. In that case, an administrator opens the person under **Users** and chooses **Disconnect**, or changes the email of the old account.

**Everyone else** connects their account themselves: they sign in with their password, open their account, and choose **Connect**.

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

`PLOTGRES_GOOGLE_ALLOWED_DOMAINS` is the domain of your Google Workspace. Plotgres compares it with the organization that Google names for the account, not with the email: anyone can make a private Google account with an address of your domain. If your Workspace has several domains, list each one.

Without this setting, every Google account can be connected, also private ones, but only by its owner in their account.

## Microsoft

This is for Microsoft Entra ID, which was called Azure Active Directory.

1. Open the [Microsoft Entra admin center](https://entra.microsoft.com/), then **App registrations**, then **New registration**.
2. For the account types, choose **Accounts in this organizational directory only**. Choose several directories only if you want to list several tenants below.
3. Under **Redirect URI**, choose **Web** and enter your address with this path, exactly:

   ```text
   https://plotgres.example.com/sign-in/microsoft/callback
   ```

4. The overview then shows the **Application (client) ID** and the **Directory (tenant) ID**.
5. Open **Certificates & secrets**, then **New client secret**. Copy the **Value**, not the ID. It is shown only once. **The secret expires**, after 24 months at the latest: [see below](#when-the-client-secret-expires).
6. Tell Microsoft to say whether an email is verified. Open **Manifest**, and add these two claims to `idToken` under `optionalClaims`:

   ```json
   "optionalClaims": {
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
   PLOTGRES_MICROSOFT_DEFAULT_ROLE=viewer
   ```

**Step 6 matters.** The email in an account of Microsoft can be any text that an administrator of a directory typed. Plotgres believes it only if Microsoft says, with `xms_edov`, that the owner of the domain confirmed it. Without step 6, nobody gets a new account or is found by their email. People then have to connect their account themselves.

- `PLOTGRES_MICROSOFT_TENANTS` can have several directory IDs, separated by commas. The names `common` and `organizations`, which mean every organization in the world, are refused. Guests of a directory count as its people.
- Personal accounts, such as those of outlook.com, are refused. To allow them, add `consumers` to the list, and choose account types with personal accounts in step 2. They can only be connected by their owner, and never create an account in Plotgres.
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
- **The name** is on the button, after "Sign in with".
- **The domains** are compared with the email of the person, whose claim `email_verified` must be true. A subdomain is another domain. In Keycloak, the email of a user is verified only after they confirmed it, or when an administrator turned on **Email verified**. If people can change their own email at the provider, it must verify the new one.
- Google and Microsoft have settings of their own, so their addresses are refused here.
- The issuer needs `https://`. `http://` works only for `localhost` and names that end in `.localhost`, for tests.
- If the certificate of the provider is from an authority of your own, put the certificate of that authority into a folder, add the folder to the container as a volume, and set `SSL_CERT_DIR` to its path.

## Turn off passwords

With `PLOTGRES_PASSWORD_SIGN_IN=false`, people can sign in only through a provider. Passwords stay stored, but do not work, and there are no links to choose one. It needs a provider that can find people by their email, so `ALLOWED_DOMAINS` or a tenant has to be set.

Do it in this order:

1. Set up the provider, and leave passwords on.
2. As an administrator, sign out, and sign in through the provider. Check under **Users** that you are still an administrator.
3. Do the same with a second administrator.
4. Set `PLOTGRES_PASSWORD_SIGN_IN` to `false`, and create the container again.

A new Plotgres is set up as always, with the token from the log and a password. The administrator needs the email that they have at the provider.

### If no administrator can sign in

For example because the provider is down or its secret expired. Whoever can change the settings of the server can always get back in:

1. Remove `PLOTGRES_PASSWORD_SIGN_IN`, and create the container again. The passwords from before work again.
2. If no administrator has a password or knows it, make a link for one of them. With Compose:

   ```sh
   docker compose exec plotgres /plotgres password-link ada@example.com
   ```

   With `docker run`, write `docker exec plotgres` in place of `docker compose exec plotgres`, and with Kubernetes `kubectl --namespace plotgres exec deployment/plotgres --`.

The command prints a link that works once and for 24 hours. The old password stops working, and that administrator is signed out everywhere. It works only for active administrators, and the audit log has it.

## What happens when someone leaves

Someone who was removed at the provider cannot sign in again, but a session that is open goes on, for up to 30 days. **Deactivate** the person in Plotgres to sign them out at once.

Signing out of Plotgres does not sign out at the provider.

## If it does not work

The page says what the person can do. The log of Plotgres says the rest, in the entry `sign-in through a provider failed` or `sign-in through a provider refused`, with the same `request_id` as on the page.

| Message or entry | Reason |
|---|---|
| The provider shows an error about the redirect address | It is not registered exactly as Plotgres sends it. Compare it with the one under **Users**, then **Sign-in** |
| "This sign-in did not start in this browser" | More than 10 minutes passed, cookies are blocked, or the page was opened at another address than `PLOTGRES_PUBLIC_URL` |
| "No account in Plotgres is connected to you" | There is no `DEFAULT_ROLE` and nobody added this email, or the provider did not verify the email |
| "This account cannot be used here" | The account is not in the domains or tenants of the settings, or its email is not verified |
| "Your account in Plotgres is connected to someone else" | The person was created again at the provider. An administrator disconnects the old one |
| `invalid_client` in the log | The client ID or the secret is wrong, or the secret expired |

Plotgres connects to the provider itself, on port 443, and not through an HTTP proxy. The hosts are `accounts.google.com`, `oauth2.googleapis.com` and `www.googleapis.com` for Google, `login.microsoftonline.com` for Microsoft, and that of the issuer. They do not have to be in `PLOTGRES_ALLOWED_HOSTS`. If another provider uses more hosts than that of its issuer, add those to the list, if you have one.

[ADR 11](adr/0011-sign-in-providers.md) has the reasons for these rules.
