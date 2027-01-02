# Devices and cloud

Three pages about your installation itself: the devices that get notifications, your plan and licence, and the connection to Maktaba Cloud.

## What it is {#what-it-is}

- **[All devices](/admin/devices)** (**Manage → People**): the phones, tablets and browsers registered to receive push notifications. Despite its name, it lists the devices registered to **your** account.
- **[Subscription](/settings/subscription)** (Manage → Subscription): this home's plan (Free, Home or Pro), its users against what the plan allows, what the plan includes and, for administrators, the license and Maktaba Cloud.
- **[Cloud status](/cloud/status)** (**Cloud server status**): whether this home is connected to Maktaba Cloud, and where an administrator connects it.

For admins, Subscription and Cloud status are in Manage, under **System**, and All devices under **People**. Everyone else finds Subscription and Cloud status in their own menu, at the top.

## How to use it {#how-to-use}

### All devices {#devices}

The table shows each device's **Platform**, **App**, **App version**, **Last seen** and **Registered** date.

- **Edit** a device to change its **Locale** or its **Notification categories**: **Jobs**, **Library**, **Subscription** and **System**. Untick a category to stop that kind of notification on that device.
- **Remove** a device and confirm. It stops receiving notifications.
- **Register device** adds one by hand. You need the **Platform**, the app's **Push token** and its **Bundle ID**; this is mainly for testing.

### Subscription {#billing}

**Plan** shows this home's plan and **Users**: how many people have an account, of how many the plan allows. **What the plan includes** lists remote access through Maktaba Cloud, more than one user, cloud backup, analytics beyond 30 days, and connecting other homes, each **Included** or **Not included**.

- **Free** is the whole library for one user on your home network.
- **Home** adds remote access, up to 4 users, cloud backup and the full analytics.
- **Pro** has no user limit and adds connecting other homes.

The home itself enforces the plan: when something is not included, the home refuses it and says why (for example _This home's Free plan allows 1 user and it has 1._). People who already have an account keep working even when the home has more users than its plan allows; only new ones are refused.

For administrators:

- **Maktaba Cloud**: a home linked to Maktaba Cloud gets the license of your cloud plan by itself and renews it every day. **Manage plan** (or **Get a plan**) opens your cloud account's billing page; **Check now** asks the license server at once. Maktaba Cloud takes no payments yet: its paid plans show **Payments coming soon**, and a paid plan is set for you by Maktaba's team.
- **License**: to use a license you received, paste it into **Paste a license** and click **Apply license**. It is checked, applied and never shown again. **Remove license** asks first, then returns the home to Free.
- A cloud license that cannot be renewed keeps working for about a month; then the home shows _Reconnect to validate the license_ and returns to Free until it can reach Maktaba Cloud again. A license Maktaba revokes stops at once.

### Watch and manage through Maktaba Cloud {#cloud-web}

Maktaba Cloud's website shows a home you are linked to, from any browser: sign in there and open **Homes**.

- **Watch** opens the home's player (`https://<your home>.<the relay>/play/`), signed in as your account on the home: libraries, series, search, Live TV and watching.
- **Manage** opens its remote (`…/manage/`): the home's status, processing and the admin pages. Only a home admin whose own link allows managing can use it; anyone else is told it is for the home's admins, and a watch-only link says so.
- A home marked as not linked offers **Open the home** instead: sign in there and link your cloud account from its Account page (see [Linked accounts](/help/account#linked-accounts)).

Maktaba Cloud serves the player and the remote; the home serves everything they show. The video goes from the home through the cloud to your browser. The cloud never sees your home's password, and you are signed in to the home with the home's own session on that address.

### Cloud status {#cloud-status}

When this home is connected, the page shows it as **Linked**, with its **Address** for administrators. A home whose relay reports to the health check shows the **Tunnel** (**Connected** or **Disconnected**), the **Server ID** and the **Last heartbeat** instead. The page refreshes every 30 seconds.

When it is not connected, the page says **Not connected to Maktaba Cloud**. An administrator connects it there, under **Connect to Maktaba Cloud**:

1. Sign in at [app.maktaba.tv/homes](https://app.maktaba.tv/homes) and, under **Connect a home**, press **Get claim code**. The code has 8 letters and digits, works once and expires after 10 minutes.
2. On this page, enter the **Claim code**, choose a **Subdomain** (the home's address through Maktaba Cloud: 2 to 30 lowercase letters, digits and hyphens) and, if you like, a **Home name**.
3. Press **Connect**. The server restarts to link with Maktaba Cloud, so anything playing stops for a moment, and the page then shows **Linked**.

Then each person links their own Maktaba Cloud account: **Open Linked accounts** on this page, or **Account → Linked accounts** in your profile menu (see [Linked accounts](/help/account#linked-accounts)).

Some servers cannot be connected from the page, for example when Maktaba's parts run as separate containers. The page then lists the steps by hand: in the server's `server.toml`, under `[cloud]`, set `enabled = true`, `claim_code` to the code and `slug` to the subdomain, then restart the server.

## What the states and messages mean {#states}

- **Enabled** / **Disabled** (Entitlements): the feature is on or off in your plan.
- **License applied.**: the new licence is active.
- **Reverted to free tier.**: the licence was removed.
- **Linked**: this home is connected to your Maktaba Cloud account.
- **Connecting**: the server is restarting to link with Maktaba Cloud.
- **Connected**: the relay tunnel is up.
- **Disconnected**: the relay is set up but the tunnel is down.
- **Not reported**: the relay does not send that value (Bandwidth is never reported yet).
- **No devices**: no device of yours is registered for notifications.
- **Device registered.** / **Device updated.** / **Device removed.**: the change was saved.

## FAQ {#faq}

### Why does All devices show only my devices? {#faq-only-mine}

The server only lists the devices of the signed-in account. Each user manages their own.

### Is All devices the same as the devices I am signed in on? {#faq-signed-in}

No. This page is about notifications. To see where you are signed in, open **Sessions** in your menu at the top.

### Do I need a licence to use Maktaba? {#faq-licence}

No. Without a licence Maktaba runs on the free tier. The **Entitlements** table shows what that includes.

### Do I need Maktaba Cloud? {#faq-cloud}

No. It is optional. To connect this home, see [Cloud status](#cloud-status). To watch Live TV away from home, see [Remote TV](/help/remote-tv). Once your home is connected, each person can link their own Maktaba Cloud account to sign in through it from anywhere: see [Linked accounts](/help/account#linked-accounts).

## When something goes wrong {#troubleshooting}

### The license document was rejected {#license-rejected}

- **What it means:** the pasted text is not a valid signed licence, or it was changed. The server's reason may follow.
- **Does Maktaba fix it itself?** No. Your current plan stays as it was.
- **What you can do:** paste the whole document again exactly as you received it, including the braces. If it still fails, ask for a new licence.

### License management is disabled in this build {#license-disabled}

- **What it means:** this copy of Maktaba was built without licence checking, so it cannot accept a licence.
- **Does Maktaba fix it itself?** No.
- **What you can do:** install an official release of Maktaba, then apply the licence.

### seat limit reached for the current subscription tier {#seat-limit}

- **What it means:** you tried to add a user but all the seats of your plan are used.
- **Does Maktaba fix it itself?** No.
- **What you can do:** remove an account on [Users](/help/users) or apply a licence with more seats.

### Could not reach the server health endpoint {#cloud-unreachable}

- **What it means:** Cloud status could not ask the server how it is; the **Tunnel** shows **Down**.
- **Does Maktaba fix it itself?** The page tries again every 30 seconds.
- **What you can do:** check [System health](/help/system-health). If the server itself is down, start it again.

### Maktaba Cloud has not accepted this home's claim code yet {#claim-pending}

- **What it means:** the home was set up with a claim code, but Maktaba Cloud has not linked it. The code expired or was already used, the subdomain is taken, or this server cannot reach the internet.
- **Does Maktaba fix it itself?** The page keeps checking and shows **Linked** once the code is accepted. An expired code is never accepted later.
- **What you can do:** get a new code at [app.maktaba.tv/homes](https://app.maktaba.tv/homes) and connect again on this page, with another subdomain if needed.

### Disconnected {#relay-down}

- **What it means:** the cloud relay is set up but its tunnel is not connected.
- **Does Maktaba fix it itself?** The page checks again every 30 seconds and shows **Connected** once the tunnel is back.
- **What you can do:** check this server's internet connection, then restart the server.
