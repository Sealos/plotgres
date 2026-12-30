# Sign-in providers

<!--
title: Sign in with Google, Microsoft, OpenID Connect or SAML
description: Set up single sign-on for Plotgres with Google, Microsoft Entra ID, Keycloak, Okta or any other OpenID Connect or SAML provider, with groups.
-->

Let people sign in to Plotgres with an account they already have at Google, Microsoft, or any provider that supports OpenID Connect or SAML 2.0, such as Keycloak or Okta. You configure this with environment variables on the server.

`PLOTGRES_PUBLIC_URL` is required, because the provider sends people back to that address. [Add or change a setting](configuration.md#add-or-change-a-setting) shows where to put the variables. On Kubernetes, use [the values of the chart](kubernetes.md#sign-in-providers).

If a setting is missing or invalid, Plotgres doesn't start, and the log says what to change. Administrators can see the current configuration under **Settings**, without the secrets.

## Who can sign in

| Setting | Effect |
|---|---|
| `..._ALLOWED_DOMAINS` | Only people from these domains can sign in. If the provider has verified their email, Plotgres connects them to their existing account |
| `PLOTGRES_MICROSOFT_TENANTS` | Only people from these directories can sign in, including their guests |
| `..._DEFAULT_ROLE` | People without an account in Plotgres get one, as `viewer` or `editor`. Without it, only people whom an administrator added can sign in |

`DEFAULT_ROLE` needs `ALLOWED_DOMAINS`, except with Microsoft. It can't be `administrator`. An administrator can change someone's role later, or you can let [groups at the provider](#groups) decide about roles and access.

Someone who already has an account in Plotgres is connected to it the first time they sign in through a provider, if:

- the provider says that their email is verified,
- the domain is in `..._ALLOWED_DOMAINS`,
- the email is the same as in Plotgres, and
- the account has never been connected to a provider and never been deactivated.

This happens only once per account. After that, Plotgres recognizes the person by the identifier from the provider. Changes to their name or email at the provider don't change their Plotgres account.

In all other cases, people connect their account themselves: they sign in with their password, open their account and choose **Connect**. They also have to do this after disconnecting a provider. If someone has no password or wants to add a second provider, an administrator can open their page under **Users** and choose **Allow connecting by email**. Their email can then connect the account one more time. The button only appears if the domain of their email is in the `ALLOWED_DOMAINS` of a provider that they aren't connected to yet.

Resetting a password also disconnects the providers, because someone who knew the old password could have connected one of their own. Whoever resets it, an administrator or the person with a "forgotten password" link, can choose to keep the providers connected. They also stay connected if you change your own password in your account, or if an administrator makes a password link for someone who had none.

You can't disconnect your own last way to sign in, even as an administrator. Another administrator can do it for you. People who have no password and use a provider can't request a "forgotten password" link either. If they need a password, an administrator [makes a link for them](security.md#users-and-passwords).

### When an email address gets a new owner

If someone leaves and their address goes to a new person, the new owner could end up in the old Plotgres account. This happens if the account was never connected to a provider. Prevent it before they sign in:

1. Open the old account under **Users**. Change its email, for example to `ada-old@example.com`, and choose **Deactivate**.
2. Let the new person sign in. They get their own account if there is a `DEFAULT_ROLE`. Otherwise, add them.

Don't use **Allow connecting by email** or **Activate** on the old account.

### Trust in the provider

When you list a domain, you trust the provider with it. Whoever administers the provider can sign in as anyone with an address in that domain, including administrators of Plotgres.

## Google

1. Open the [Google Cloud console](https://console.cloud.google.com/), and choose or create a project.
2. Open **Google Auth Platform** and answer the questions about the app. If everyone is in your Google Workspace, choose **Internal** as the audience, so that Google itself keeps everyone else out.
3. Open **Clients**, then **Create client**, and choose the type **Web application**.
4. Under **Authorized redirect URIs**, add your address with exactly this path:

   ```text
   https://plotgres.example.com/sign-in/google/callback
   ```

5. Copy the client ID and the client secret. Google shows the secret only once.
6. Set the variables and recreate the container:

   ```text
   PLOTGRES_GOOGLE_CLIENT_ID=123-abc.apps.googleusercontent.com
   PLOTGRES_GOOGLE_CLIENT_SECRET=...
   PLOTGRES_GOOGLE_ALLOWED_DOMAINS=example.com
   PLOTGRES_GOOGLE_DEFAULT_ROLE=viewer
   ```

`PLOTGRES_GOOGLE_ALLOWED_DOMAINS` is the domain of your Google Workspace. Plotgres compares it with the organization that Google reports for the account, because anyone can create a private Google account with an address in your domain. To create an account or connect someone to an existing one, the domain of the email has to be in the list too.

Google reports one domain per account, and doesn't document which one it is for people in a secondary domain. If your Workspace has several domains, list them all and test with a person from each.

Without this setting, any Google account can be used, including private ones, but only after its owner has connected it in their Plotgres account.

## Microsoft

These steps are for Microsoft Entra ID, formerly Azure Active Directory.

1. Open the [Microsoft Entra admin center](https://entra.microsoft.com/), then **App registrations**, then **New registration**.
2. For the account types, choose **Single tenant only** with the name of your directory (formerly **Accounts in this organizational directory only**). Choose several directories only if you want to list several tenants below.
3. Under **Redirect URI**, choose **Web** and enter your address with exactly this path:

   ```text
   https://plotgres.example.com/sign-in/microsoft/callback
   ```

4. Copy the **Application (client) ID** and the **Directory (tenant) ID** from the overview.
5. Open **Certificates & secrets**, then **New client secret**. Copy the **Value**, not the ID. Microsoft shows it only once. The secret expires after 24 months at the latest, so plan to [replace it](#when-the-client-secret-expires).
6. Make Microsoft report whether an email is verified. Open **Manifest** and set `optionalClaims` to this value. If it already has claims, add the two under `idToken`:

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

7. Set the variables and recreate the container:

   ```text
   PLOTGRES_MICROSOFT_CLIENT_ID=00001111-aaaa-2222-bbbb-3333cccc4444
   PLOTGRES_MICROSOFT_CLIENT_SECRET=...
   PLOTGRES_MICROSOFT_TENANTS=aaaabbbb-0000-cccc-1111-dddd2222eeee
   PLOTGRES_MICROSOFT_ALLOWED_DOMAINS=example.com
   PLOTGRES_MICROSOFT_DEFAULT_ROLE=viewer
   ```

Don't skip step 6. The email of a Microsoft account can be any text that a directory administrator typed in, so Plotgres only trusts it if the `xms_edov` claim says it is verified. Without that claim, nobody can sign in if `PLOTGRES_MICROSOFT_ALLOWED_DOMAINS` is set. If you haven't set the domains either, nobody gets a new account, and people have to connect their existing account themselves.

Set `PLOTGRES_MICROSOFT_ALLOWED_DOMAINS` to the domains of your organization. Guests count as members of the directory, and Microsoft also reports their email as verified if they use a personal account, a Google account or a code sent to their address. Without the list, guests from any domain can get in:

| | With the domains | Without |
|---|---|---|
| Someone who has an account in Plotgres | The email connects them, once | They sign in with their password and connect it themselves |
| Someone new | Gets an account if there is a `DEFAULT_ROLE` | The same, and so does every guest with a verified email |
| Someone with another domain, such as a guest | Refused | As above |

`PLOTGRES_MICROSOFT_TENANTS` accepts several directory IDs, separated by commas. `common` and `organizations`, which stand for every organization in the world, are refused. The national clouds of Microsoft, such as the one for the US government, are not supported.

Personal accounts, such as those from outlook.com, are refused by default. To allow them, add `consumers` to the tenants, and choose account types that include personal accounts in step 2. Their owners have to connect them to an existing Plotgres account, because a personal account never creates a new one. The list of domains doesn't apply to them.

Avoid replacing the app registration with a new one. Microsoft gives people a different identifier for each app, so everyone would have to be connected again.

### When the client secret expires

Once the secret has expired, nobody can sign in with Microsoft. The page says that the provider does not answer as expected, and the log shows `invalid_client`. Microsoft doesn't always send a reminder, so put the date in your calendar.

1. Before the old secret expires, create a new one under **Certificates & secrets**. Both work until then.
2. Change `PLOTGRES_MICROSOFT_CLIENT_SECRET`, or the file that `PLOTGRES_MICROSOFT_CLIENT_SECRET_FILE` names, and recreate the container. People stay signed in.
3. Delete the old secret.

## Any other provider

Register Plotgres as a confidential web application with the authorization code flow and this redirect address:

```text
https://plotgres.example.com/sign-in/oidc/callback
```

Then set these variables:

```text
PLOTGRES_OIDC_ISSUER=https://login.example.com/realms/example
PLOTGRES_OIDC_CLIENT_ID=plotgres
PLOTGRES_OIDC_CLIENT_SECRET=...
PLOTGRES_OIDC_NAME=Example Inc.
PLOTGRES_OIDC_ALLOWED_DOMAINS=example.com
PLOTGRES_OIDC_DEFAULT_ROLE=viewer
```

`PLOTGRES_OIDC_ISSUER` has to match what the provider calls itself exactly, including any trailing slash. You can find it as `issuer` in the document at that address plus `/.well-known/openid-configuration`. For Keycloak it is `https://<host>/realms/<realm>`, and for Okta `https://<name>.okta.com`. It needs `https://`, except for tests on `localhost` and names that end in `.localhost`. Google and Microsoft are refused here, because they have their own settings.

`PLOTGRES_OIDC_NAME` is the text on the button, after "Sign in with".

`PLOTGRES_OIDC_ALLOWED_DOMAINS` is compared with the person's email. The claim `email_verified` must be true, in the ID token or the UserInfo response. Subdomains count as separate domains. In Keycloak, an email is only verified once the user has confirmed it or an administrator has turned on **Email verified**. If people can change their own email at the provider, make sure that it verifies the new one.

Set the client authentication at the provider to `client_secret_basic`, often called "Basic" and usually the default. Plotgres uses `client_secret_post` only if the provider supports that one and not `client_secret_basic`.

If the provider's certificate comes from your own certificate authority, put the CA certificate into a folder, mount the folder into the container as a volume, and set `SSL_CERT_DIR` to its path.

### Changing the issuer

Plotgres identifies people by the issuer. If it changes, for example because you rename the realm or move the provider to another host, everyone looks like a new person, and their email doesn't connect them again.

Before you change it, turn passwords on and check that an administrator can sign in with one. Afterwards, people connect the provider again in their account, or an administrator chooses **Allow connecting by email** for them.

## SAML

Use SAML only if your provider doesn't support OpenID Connect, which is simpler and has fewer ways to go wrong. The rules for people, domains and roles are the same.

Register Plotgres at the provider with the first two values below, or with its metadata, which contains both. Administrators also find them under **Settings**.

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

The provider's metadata tells Plotgres where people sign in and which certificates to trust, so its address needs `https://`. If the provider only gives you a file, set `PLOTGRES_SAML_METADATA_FILE` to its path in the container instead. The file must describe exactly one provider.

For the attributes, use the exact names that the provider sends, not the friendly names. If one is missing, the log lists the names that arrived.

None of these settings is secret, and Plotgres needs no key for SAML.

Sign-in always has to start at Plotgres. If you want a tile or link at the provider, point it to `https://plotgres.example.com/sign-in/saml`.

### Who someone is

Plotgres needs an identifier that stays the same when someone's name or email changes. It asks the provider for a persistent `NameID` and uses that. If your provider can't send one, set `PLOTGRES_SAML_ID_ATTRIBUTE` to an attribute that never changes and is never given to someone else, such as an account or employee number.

Plotgres refuses these as identifiers:

- a transient `NameID`, which is different at every sign-in
- an email or user name as the `NameID`, even if it is labelled persistent, because the next person with that address would get the account
- an attribute with an `@` in its value, for the same reason. The university attributes `subject-id`, `pairwise-id` and `eduPersonUniqueId` are accepted

Decide this before people start to sign in. If you change it later, or the provider's entity ID changes, Plotgres treats everyone as a new person, and their email [doesn't connect them again](#who-can-sign-in).

### Whether an email is verified

SAML has no standard way to say that an email is verified. By setting `PLOTGRES_SAML_ALLOWED_DOMAINS`, you confirm that the provider only sends correct addresses for these domains. **Don't set it if people can enter their own email at the provider without a check**, because someone could enter the address of a Plotgres administrator. If the provider sends an attribute `email_verified`, Plotgres refuses everyone for whom it isn't `true`.

### When the certificate changes

With a metadata URL, you don't have to do anything. Plotgres reads the metadata every hour, and again when a signature doesn't match. It accepts every certificate listed there, so the change goes unnoticed if the provider lists the new certificate next to the old one. If the metadata can't be read, Plotgres keeps using the last version for up to 24 hours. After that, nobody can sign in with this provider until it can be read again.

With a metadata file, replace the file. It can contain both certificates, and Plotgres picks it up in the same way, without a restart.

Expired certificates are refused. Metadata can also have an expiry date of its own. After that, nobody can sign in with this provider until Plotgres gets new metadata, and you'll see a message in **Settings** and in the log. Passwords and other providers still work. If you use a file, replace it before it expires.

### Keycloak

These steps were tested with Keycloak 26.8.4.

1. Open your realm, then **Clients**, then **Create client**. Choose the type **SAML**. As the **Client ID**, enter the entity ID of Plotgres, `https://plotgres.example.com/api/sign-in/saml/metadata`.
2. Enter `https://plotgres.example.com/api/sign-in/saml/acs` as the only **Valid redirect URI** and as the **Master SAML Processing URL**. Save.
3. In the client under **Settings**, set **Name ID format** to **persistent**, and leave **Sign documents** on. Under **Keys**, turn off **Client signature required**.
4. Under **Client scopes**, open the scope that ends in **-dedicated**, and add these mappers:

   | Mapper | Property | SAML attribute name |
   |---|---|---|
   | User Property | `email` | `email` |
   | User Property | `emailVerified` | `email_verified` |
   | User Property | `firstName` | `name` |

   Don't leave out `emailVerified` if people can change their own email.

5. Set the variables:

   ```text
   PLOTGRES_SAML_METADATA_URL=https://login.example.com/realms/example/protocol/saml/descriptor
   PLOTGRES_SAML_NAME=Example Inc.
   PLOTGRES_SAML_ALLOWED_DOMAINS=example.com
   PLOTGRES_SAML_DEFAULT_ROLE=viewer
   ```

### Okta

These steps follow Okta's documentation and haven't been tested with a real account. After your first sign-in, check that you are in the right Plotgres account.

1. In the Admin Console, open **Applications**, then **Create App Integration**, and choose **SAML 2.0**.
2. Enter the ACS URL of Plotgres as the **Single sign-on URL**, and use it for the recipient and the destination too. **Audience URI (SP Entity ID)** is the entity ID.
3. Add these attribute statements. `id` is the user's ID in Okta. You need it because the application username is usually an email, even with the persistent format.

   | Name | Value |
   |---|---|
   | `id` | `user.getInternalProperty("id")` |
   | `email` | `user.email` |
   | `name` | `user.displayName` |

4. Open **Sign On** and copy the metadata URL.
5. Set the variables:

```text
PLOTGRES_SAML_METADATA_URL=https://example.okta.com/app/EXAMPLE/sso/saml/metadata
PLOTGRES_SAML_NAME=Okta
PLOTGRES_SAML_ID_ATTRIBUTE=id
PLOTGRES_SAML_ALLOWED_DOMAINS=example.com
PLOTGRES_SAML_DEFAULT_ROLE=viewer
```

### Microsoft Entra ID

Prefer [Microsoft with OpenID Connect](#microsoft), where Microsoft reports whether an email is verified. The steps for SAML follow Microsoft's documentation and haven't been tested with a real directory.

1. In the Microsoft Entra admin center, open **Enterprise apps**, create your own application, and choose **SAML** under **Single sign-on**.
2. Enter the entity ID of Plotgres as the **Identifier (Entity ID)** and its ACS URL as the **Reply URL (Assertion Consumer Service URL)**.
3. Leave **Attributes & Claims** as they are. The email must come from `user.mail`.
4. Copy the **App Federation Metadata Url**.
5. Set the variables:

```text
PLOTGRES_SAML_METADATA_URL=https://login.microsoftonline.com/TENANT/federationmetadata/2007-06/federationmetadata.xml?appid=APPLICATION
PLOTGRES_SAML_NAME=Microsoft
PLOTGRES_SAML_ID_ATTRIBUTE=http://schemas.microsoft.com/identity/claims/objectidentifier
PLOTGRES_SAML_EMAIL_ATTRIBUTE=http://schemas.xmlsoap.org/ws/2005/05/identity/claims/emailaddress
PLOTGRES_SAML_NAME_ATTRIBUTE=http://schemas.microsoft.com/identity/claims/displayname
PLOTGRES_SAML_ALLOWED_DOMAINS=example.com
PLOTGRES_SAML_DEFAULT_ROLE=viewer
```

Add groups to the claims only if [Plotgres reads them](#groups), and then only the groups assigned to the application. Otherwise the response can get too large.

### What is not supported

- sign-in that starts at the provider
- signed requests and encrypted assertions: turn off both at the provider
- signatures with SHA-1 or ECDSA, and RSA keys below 2,048 bits
- signing out of Plotgres and the provider at the same time

## Groups

Plotgres can read which groups people are in at the provider, and give each group a role and access to connections. This is off until you set the variable for your provider:

| Provider | Setting | What has the groups |
|---|---|---|
| OpenID Connect | `PLOTGRES_OIDC_GROUPS_CLAIM` | A claim in the ID token or UserInfo, such as `groups`. For a nested claim, use a path that starts with `/`, such as `/realm_access/roles` |
| Microsoft | `PLOTGRES_MICROSOFT_GROUPS_CLAIM` | `groups`, or `roles` for the app roles of the registration |
| SAML | `PLOTGRES_SAML_GROUPS_ATTRIBUTE` | An attribute |
| Google | none | [Not available](#groups-at-google) |

You can also [make groups in Plotgres](getting-started.md#groups). Those need no provider, and signing in doesn't change them.

Administrators choose what each provider group gives under **Users**, **Groups**. You can also assign roles with environment variables, so that a new installation is ready without any clicks. Roles set this way can't be changed in the app:

```text
PLOTGRES_OIDC_GROUPS_CLAIM=groups
PLOTGRES_OIDC_VIEWER_GROUPS=Everyone
PLOTGRES_OIDC_EDITOR_GROUPS=Data Team; cn=analysts,ou=groups,dc=example
```

Separate groups with a semicolon, because names can contain commas. Names are case-sensitive, must match exactly, and can have up to 500 characters. Each of these variables can list up to 200 groups. In the app, you can't add more groups once a provider has 200, including those from the variables.

**Choose a claim that people can't edit themselves.** Some providers let people edit attributes of their own account, and an administrator there can put such an attribute into the token. Whoever can change the claim controls access in Plotgres. With several Microsoft tenants, that includes the administrators of every one of them, who decide who is in a group or has an app role there.

### What groups give

Access from a group is separate from the access that you give someone directly. When someone leaves the group, they lose only what the group gave them.

For a connection, the highest access level counts, whether it comes from a group, an exception for this person, or the default. A group never takes access away.

A role from a group replaces the one that an administrator set, even if it is lower. With several groups, the highest role counts. While a group decides the role, nobody can change it in the app, and the user's page says so. Once the provider reports that the person is no longer in any such group, the role that an administrator set applies again.

A lower role from a group stays if the person signs in another way or disconnects the provider, or if you turn off reading groups. Otherwise, people could get a higher role by avoiding the provider. The lower role ends when the person signs in with the same provider account again, when you give them another role, or when you remove the group. If Plotgres no longer reads groups there, or the provider is gone, signing in won't end it, so use one of the other two ways.

New people get an account if one of their groups gives a role, even without a `DEFAULT_ROLE`. The provider still has to verify their email, and the domain has to be in `ALLOWED_DOMAINS` (optional for Microsoft).

If an account exists only because of a group, it is deactivated when the person leaves the last group that gives them a role. They can't sign in until they are in one again. If an administrator deactivates or activates them, that decision is permanent. Giving them a password makes the account independent of groups.

To see where someone's access comes from, open their page under **Users**, or **Access** on a connection. The audit log records every change with the name of the group.

### When changes apply

Plotgres updates what groups give at each sign-in:

| The person signs in | What came from groups |
|---|---|
| through the provider, which names the group | stays |
| through the provider, which no longer names it | ends |
| through the provider, but [the groups can't be read](#if-groups-cannot-be-read) | stays, by default without a limit |
| with a password, or through another provider | ends. They get it back when they sign in through the first one again |
| not at all | stays, see below |

This applies to the person, on all their devices. If Ada signs in with a password on her phone, she also loses her group access on her laptop, where she signed in through the provider. Any running queries that depend on the group are cancelled. Her alerts, reports, public links, embedded dashboards and access tokens that need it stop working until she signs in through the provider again. Her account page says why. People who get access from groups should therefore always sign in through the provider. If Plotgres reads groups from two providers, only those of the last sign-in count.

#### How long access lasts without a new sign-in

A session ends after 7 days without use, and after 30 days at most. Changing the password doesn't extend it. To make people with access from a group sign in again sooner, choose a time from 1 hour to 30 days under **Settings**, **Groups at providers**. It applies immediately, including to people who are signed in, and also limits how long people keep access when their groups can't be read.

- Alerts, reports, public links and [embedded dashboards](embedding.md) keep working after this time, until the person signs in again or is deactivated. Deactivate people who leave.
- Access tokens pause after this time, or [30 days after the last sign-in](public-api.md#when-people-leave) if that is sooner. They work again after the next sign-in. Use a [service token](public-api.md#service-tokens) for a program that must not stop.
- Accounts that exist only because of a group are deactivated when no group gives them a role any more, and also at a sign-in after this time if the groups can't be read. This deletes their access tokens. If the account is activated again by a later sign-in, the person has to make new ones.

To take everything away from one person immediately, deactivate them. **End all sessions** on their page only makes them sign in again.

#### When you change the configuration

If you change what a group gives, it applies immediately to everyone who was in the group at their last sign-in. A group that you add takes effect the next time each person signs in.

If you turn off reading groups for a provider, everything that came from them ends at the next start of Plotgres, except for lower roles, which stay [as described above](#what-groups-give). The person's page says so. If you only remove a group from a variable, or remove `ADMINISTRATORS_FROM_GROUPS`, that role ends at the next start.

If you run several instances, give them all the same settings. Otherwise each one ends the group access that it isn't configured to read.

### If groups cannot be read

If the claim is missing, Plotgres assumes that the person is in no group, because most providers leave it out in that case. If you remove the claim at the provider by mistake, people lose what the groups gave at their next sign-in, and get it back once the claim is there again.

If the provider sends something other than a list of names, says only that there are too many groups, or doesn't respond, the person can still sign in and keeps what they had. You can find the reason in the log, under **Settings** and on the user's page.

By default, they keep it for as long as the groups can't be read. Set a [shorter time](#when-changes-apply) to limit this, especially if people can create groups themselves: someone could join so many groups that the list can't be read, and keep access that they should have lost.

### Administrators from groups

Whoever manages a group that makes people administrators decides who has full control of Plotgres. You therefore have to allow it separately for each provider:

```text
PLOTGRES_OIDC_ADMINISTRATORS_FROM_GROUPS=true
PLOTGRES_OIDC_ADMINISTRATOR_GROUPS=Plotgres administrators
```

**Keep one administrator who has a password, is in none of these groups, and got the role in Plotgres.** Someone who is an administrator only through a group loses the role when they sign in with a password, unless they are the last administrator.

The last administrator who can sign in keeps the role even if no group gives it to them any more. The log, **Settings** and the audit log say so. Once you make someone else an administrator, the role ends at the next sign-in. The app also refuses changes to a group that would remove the last administrator.

Don't rely on this alone. Plotgres can't tell whether another administrator is really able to sign in, and still counts someone who got the role from a group and has since left, or whose provider is down. The last person who could actually sign in can then lose the role.

To get back in, use the [`password-link`](#if-no-administrator-can-sign-in) command. It works for everyone who is an active administrator at that moment, including through a group, and makes their role independent of groups. It can't make anyone else an administrator.

### Groups with Keycloak

This follows Keycloak's documentation and hasn't been tested with a real server.

- Realm roles are already in the token: set `PLOTGRES_OIDC_GROUPS_CLAIM=/realm_access/roles`. The mapper "realm roles" in the scope `roles` needs **Add to ID token** or **Add to userinfo**. Client roles are at `/resource_access/<client>/roles`.
- Groups need a "Group Membership" mapper in the client's dedicated scope, with `groups` as the claim name. With **Full group path**, names start with a slash, such as `/data/analysts`.
- With SAML, add a "Group list" or "Role list" mapper. It doesn't matter if each name is sent as a separate attribute.

### Groups with Okta, Dex and others

Some providers only send groups if Plotgres requests an extra scope. Set `PLOTGRES_OIDC_GROUPS_SCOPE`, often to `groups`. Leave it out if you don't need it, because other providers refuse scopes that they don't know. This has been tested with Dex, but not with Okta.

### Groups with Microsoft

These steps follow Microsoft's documentation and haven't been tested with a real directory.

1. In the app registration, open **Token configuration**, then **Add groups claim**. Choose **Security groups**, or **Groups assigned to the application** if your licence includes it. Leave the ID token at **Group ID**.
2. Set `PLOTGRES_MICROSOFT_GROUPS_CLAIM=groups`.
3. Under **API permissions**, check that the delegated permission **User.Read** of Microsoft Graph is there. New registrations have it. If people can't consent to it themselves, choose **Grant admin consent**.

Microsoft sends object IDs instead of names, so enter those in Plotgres, in lower case. You can find the ID in the overview of each group.

If someone is in more than 200 groups, Microsoft leaves the groups out of the token. Plotgres then asks Microsoft Graph which of the groups in your list the person is in, including through nested groups. It uses that person's sign-in and asks about no other groups or people, so **User.Read** is enough. The server has to be able to reach `graph.microsoft.com` on port 443. If Microsoft doesn't answer, [the person keeps what they had](#if-groups-cannot-be-read).

App roles don't have this limit. Define them under **App roles** in the registration, and assign people or groups to them in the enterprise application. Then set `PLOTGRES_MICROSOFT_GROUPS_CLAIM=roles`, and enter the **Value** of each role instead of an ID.

With SAML, Microsoft sends at most 150 groups. Beyond that it sends only a link, which Plotgres doesn't follow, so the person keeps what they had. Use OpenID Connect, or send only the groups assigned to the application.

### Groups at Google

Plotgres can't read groups from Google. Google doesn't include them in its tokens, and its API silently leaves out groups whose members the person isn't allowed to see, so the answer can be incomplete.

Give people roles and access in Plotgres, or put a provider in between that knows the groups and supports OpenID Connect or SAML. Google Workspace can also send groups with SAML, but this hasn't been tested with Plotgres.

## Turn off passwords

With `PLOTGRES_PASSWORD_SIGN_IN=false`, people can only sign in through a provider. Existing passwords stay stored but don't work, and nobody can get a link to choose one, including [by email](configuration.md#email). At least one of the `ALLOWED_DOMAINS` settings has to be set.

1. Set up the provider, and leave passwords on.
2. As an administrator, sign out and sign in through the provider. Check under **Users** that you are still an administrator.
3. Do the same with a second administrator.
4. Set `PLOTGRES_PASSWORD_SIGN_IN` to `false` and recreate the container.

Anyone who was disconnected or deactivated before can't connect their account without a password. Choose **Allow connecting by email** for them.

You can then only add users whose email domain is in the list of a provider. Invitations by email explain how to sign in. To send one again to someone who hasn't signed in yet, open their page under **Users** and choose **Send an invitation**.

A new installation is still set up with the token from the log and a password. Give the administrator the same email that they have at the provider.

### If no administrator can sign in

This can happen if the provider is down or its secret has expired. Anyone who can change the server's settings can get back in:

1. Remove `PLOTGRES_PASSWORD_SIGN_IN` and recreate the container. The old passwords work again.
2. If no administrator has a password or remembers it, make a link for one of them. With Compose:

   ```sh
   docker compose exec plotgres /plotgres password-link ada@example.com
   ```

   With `docker run`, use `docker exec plotgres` instead of `docker compose exec plotgres`. On Kubernetes, use `kubectl --namespace plotgres exec deployment/plotgres --`. Without Docker, see [the service](installation.md#install-the-service).

The command only works for active administrators. It prints a link that works once, within 24 hours. The old password stops working immediately, and the administrator is signed out everywhere.

It also removes their [second factor](security.md#two-factor-authentication-2fa) and disconnects their providers, in case someone else connected them. The command lists the providers, so that they can be connected again afterwards. The audit log records all of this.

<a id="sessions-go-on-when-settings-change"></a>

## Open sessions when settings change

Removing a provider, a domain or a tenant, or turning off passwords, prevents new sign-ins that way. People who are already signed in stay signed in for up to 30 days. To sign someone out immediately, open their page under **Users** and choose **End all sessions**.

## What happens when someone leaves

**Deactivate** the person in Plotgres. This ends all their access immediately. If you only remove them at the provider, they can't sign in through it any more, but:

- If they have a password in Plotgres, they can still sign in with it. They then have only the access that you gave them directly, or by default.
- An open session lasts for up to 30 days, or for [the time that you chose for people with groups](#when-changes-apply).
- Their alerts, reports, public links and [embedded dashboards](embedding.md) keep working without a limit.
- Their access tokens [pause after a while](public-api.md#when-people-leave) if they have no password, or have access from a group.

Signing out of Plotgres doesn't sign people out at the provider.

## If it does not work

The page tells the person what they can do. For the details, look in the Plotgres log for `sign-in through a provider failed` or `sign-in through a provider refused`, with the same `request_id` as on the page.

| Message or entry | Reason |
|---|---|
| The provider shows an error about the redirect address | The registered address isn't exactly the one that Plotgres sends. Compare it with the one under **Settings** |
| "This sign-in did not start in this browser" | More than 10 minutes passed, cookies are blocked, or the page was opened at an address other than `PLOTGRES_PUBLIC_URL` |
| "No account in Plotgres is connected to you" | There is no `DEFAULT_ROLE` and nobody added this email, the provider did not verify the email, or its domain is not in the list for Google |
| "This account cannot be used here" | The account is outside the allowed domains or tenants, or the provider doesn't say that its email is verified. The log says which |
| "Your account in Plotgres is connected to someone else" | The person's account at the provider was deleted and created again, or the address now belongs to someone else. If it is the same person, an administrator disconnects the old identity, and the person connects again [as described above](#who-can-sign-in). If not, see [When an email address gets a new owner](#when-an-email-address-gets-a-new-owner) |
| "You may use Plotgres only as a member of certain groups" | The account exists only because of a group, and the person is no longer in [one that gives a role](#what-groups-give), or their groups could not be read. The log says which |
| `the groups of a person are not known` in the log | [The groups could not be read](#if-groups-cannot-be-read). The entry says why. `status 403` from Microsoft Graph means that the permission `User.Read` is missing |
| Someone is in a group, but gets nothing | Check that the name matches exactly, including upper and lower case. The entry `groups read` in the log says how many groups arrived and how many of them are in your list. If none arrived, the claim has another name or needs a scope |
| "You are signed out, so nothing was connected" | The session ended while the person was at the provider. They sign in and choose **Connect** again |
| "There is an account in Plotgres with your email, but it is not connected to you" | The email alone doesn't open this account: it was connected or deactivated before, or there is no list of domains for Microsoft |
| "The provider did not confirm who you are" | The log says what is wrong with the response. With SAML, the cause is often a different entity ID, a `NameID` that is [not accepted](#who-someone-is), or a provider clock that is more than 3 minutes ahead or 90 seconds behind |
| "The provider did not let you continue, or you cancelled" | The person cancelled, could not sign in at the provider, or isn't allowed to use Plotgres there. SAML calls this `AuthnFailed` or `RequestDenied` |
| "The provider refused the request of Plotgres" | Only with SAML. The entry has the provider's status codes, and the provider's own log usually says more. `InvalidNameIDPolicy` means that it has no persistent `NameID`: [name an attribute](#who-someone-is). `Requester` alone often means that Plotgres isn't registered with its entity ID or ACS URL, or that the provider wants signed requests. `Responder` alone is an error at the provider |
| "The answer of the provider is too large", "cannot be read" or "took too long to arrive" | Only with SAML. If it is too large, the person is usually in many groups: send only those that Plotgres needs, or none. For the others, try again |
| `metadata of the provider` in the log | The address doesn't answer, or returns a web page. Open it in a browser: it must be XML that starts with `EntityDescriptor`. `valid only until` means that the metadata has expired |
| `invalid_client` in the log | The client ID or secret is wrong, the secret has expired, or the client is registered for a different authentication method than the one in the entry |

Plotgres connects to the provider directly on port 443. It doesn't use an HTTP proxy. If you restrict outgoing traffic, allow these hosts:

- Google: `accounts.google.com`, `oauth2.googleapis.com` and `www.googleapis.com`
- Microsoft: `login.microsoftonline.com`, and `graph.microsoft.com` if you read groups
- Any other provider: the host of the issuer, or of `PLOTGRES_SAML_METADATA_URL`

You don't have to add them to `PLOTGRES_ALLOWED_HOSTS`. If you use that setting and your OpenID Connect provider also uses hosts other than its issuer's, add those to the list.

The design decisions are in [ADR 13](adr/0013-sign-in-providers.md) for providers, [ADR 20](adr/0020-saml.md) for SAML and [ADR 24](adr/0024-groups-of-providers.md) for groups.
