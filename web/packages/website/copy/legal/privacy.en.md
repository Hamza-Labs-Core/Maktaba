---
title: Privacy
description: What Maktaba's website, apps and cloud do with your information, in plain words: no cookies, no analytics, and your library stays in your home.
updated: 2026-12-25
apps-source: sha256:e96d9ab39031b484d62dc45bfb93f4f4f67e59be7cc7927031b4251da2642acc
---

Maktaba runs in your home, and your films, series and recordings stay there. This website sets no cookies and counts no visitors. Nothing about you or what you watch is sent to us unless you use Maktaba Cloud, link a plugin store account, send us a problem report or agree to share anonymous usage data. Your home does download public files from us, such as the list of new releases, and gets a secure name from us; both are explained below. The cloud's statistics are only anonymous totals, deleted after 90 days. A Maktaba Cloud account, if you make one, holds what it needs to work, and its emails go through Resend, a company in the United States.

## This website {#website}

- It sets no cookies.
- It runs no analytics script and shows no advertising.
- It loads nothing from another website.
- Cloudflare serves this website. As for any site it serves, Cloudflare counts the requests to the whole site: how many, from which countries, and how many failed. These are totals, not a record of you. [Cloudflare's privacy policy](https://www.cloudflare.com/privacypolicy/) covers what Cloudflare itself keeps.
- The install guides' forms keep every answer in the page. Nothing you type there is sent anywhere.

## The apps {#apps}

What Maktaba's apps send, and to whom:

- **To your home.** Your home is the computer that runs Maktaba, looked after by whoever set it up, not by us.
  - **Crash reports** go to your home only when you turn on **Send crash reports**. It is off until you turn it on, and you can turn it off at any time.
  - **Problem reports** go to your home only when you send one from **Report a problem**. The form shows you everything it will send first.
  - Before anything is sent, the apps mask sign-in tokens, email addresses, home folder names, card numbers and network addresses in it. No videos, messages or file contents are sent.
- **To Maktaba.** From the apps directly, only what Maktaba Cloud needs, when you use it:
  - the email and password you type to sign in to a Maktaba Cloud account, and the calls that list and reach your homes;
  - a TV showing a sign-in code asks us for that code, with its platform and the app's version, and no account. We keep those and the TV's country: the code works for 10 minutes, and its record goes an hour later.
- **Problem reports to Maktaba.** A problem report reaches us, through your home, only when both of these are true:
  - your home's admin turned on **Let people send problem reports to Maktaba** (it is off until they do);
  - you ticked **Also send to Maktaba** on the form (it is unticked until you do).
- **To your TV, when you cast.** A Cast or AirPlay receiver you choose gets the stream of what you play, and nothing else. It is never given your home's local address: a Cast receiver reaches your home by its public secure name, with a permission that lets it play and nothing more, for at most 6 hours; an AirPlay receiver at home plays from your home's secure name when your home has one and your device reaches it there, and otherwise from the app on your device, which fetches the stream from your home over its secure connection.
- **To anyone else.** Nothing. No analytics or crash-reporting service is built into the apps.

When a problem report does come to us: before it leaves your home, names, titles, file names, folders and network addresses are removed, and you appear only as `user-1`. We see which home sent it, so we can answer, never who you are. We keep it for 90 days, and your home's admin can delete every report of the home at any time, with **Delete what Maktaba has**.

When crash reports are off, no crash report leaves your device.

## Anonymous usage data {#usage}

You can help us see what works and what breaks. It is off until someone turns it on, and each switch answers only for itself:

- **The web app** asks once, on each device. If you press **Share**, it sends its version, the kind of device, its system and language, how often each part of the app is opened, and the kinds of errors that happen. You can change your answer in Preferences → Privacy.
- **Your home** sends a report once a day only if its admin turns that on in Settings → Privacy: Maktaba's version, the system and how it was installed, rough ranges for how many videos, libraries, users and machines there are, which apps are used with rough ranges for how many people use each and how much, which features and components are on, and the kinds of errors. The admin can see exactly what is sent.
- **The apps from the app stores** neither ask nor send any.

It never holds file names, titles, transcripts, searches or who you are. It carries a random ID that is not linked to a person, an account or a home. It reaches us from your home, and we use the network address it comes from only in memory, to limit how much is sent, and never store it.

We keep what the web app sends for 90 days at most, and a home's daily reports for 400 days (the kinds of errors in them for 90). **Delete what this app sent** and **Delete what this server sent**, next to the switches, ask us to delete it sooner.

## Maktaba Cloud and the relay {#cloud}

Maktaba Cloud lets you reach your home from outside it, through the relay. This is the cloud's privacy policy, word for word as the relay itself publishes it to apps:

{{policy}}

To use any of these rights, write to the contact above.

## What your home downloads from us {#downloads}

Your home asks our servers for public files. These requests hold no account, no ID of your home and nothing about you or your library. As with any download, Cloudflare, which serves the files for us, sees the network address that asks.

- **Updates.** Every few hours your home reads the list of new releases on this website. The address it reads names your system (for example Windows) and the kind of releases you follow, nothing more. The updates themselves come from GitHub, which your home also asks when this website cannot be reached. The person who looks after your home can turn the checks off with the setting `MAKTABA_UPDATE_DISABLE=1`.
- **Withdrawn licences.** Once a day your home reads the public list of licences that are no longer valid.
- **Plugins.** While you use plugins, your home reads the list of plugins, and every few minutes checks the list of those withdrawn for safety. It also downloads the plugins you install. These requests name the version of Maktaba.

**If you link a plugin store account,** your home's requests to the store are signed with a key made for the store alone, so the store knows which account they belong to. When you link it, your home sends the store its name, its system and its version of Maktaba. After that it asks each day which paid plugins you own, sends any purchase, rating or report you make, and tells the store each day which plugins it has installed. The setting `MAKTABA_TELEMETRY_ENABLED=off` stops that daily list, and removing the link stops all of it.

## A secure name for your home {#home-name}

So that TVs and AirPlay can reach your home on your own network with a certificate they trust, your home gets a secure name from us, with or without an account. It is on until your home's admin turns it off (Settings → Storage & discovery, **A secure name for this home**); then your home sends us nothing for it.

- **What your home sends us:** its public key and a certificate request signed with it. Nothing else: no account, email, library, titles, addresses or device names.
- **What we keep:** your home's ID (made from its public key), its name, its certificate, and when it last asked, until 120 days after its last request. The network a request comes from is counted in memory for our limits, and never stored.
- **Who else sees it:** the certificate authority that issues the certificate (Let's Encrypt, ZeroSSL or Google Trust Services) gets the request, and the name is published in public Certificate Transparency logs, as every certificate is. The name is a random-looking code: it names no person and no address.
- **When a device looks the name up** on your network, its DNS asks our name server for it. Our name server answers from the name alone and keeps no record of the names asked.

## Your Maktaba Cloud account {#account}

You need no account to use Maktaba at home. If you make one, the list above says what it holds, for how long, and who handles it for us.

**Emails.** We write to you only about your account: to confirm your address, to reset your password, when someone tries to sign up with your address, and about payments and limits. We send no advertising.

- **Resend** delivers them. It sends them from Ireland and stores them in the United States: your email address, the email itself with its link, and whether it arrived. It keeps them for 30 days. [Resend's own page](https://resend.com/security/gdpr) says how it protects them.
- An address that could not be reached, or that marked an email as spam, stays on Resend's list of addresses it no longer writes to.
- The links stop working after an hour (a password) or a day (a confirmation), long before Resend deletes the email.
- The emails load nothing from anywhere, and neither we nor Resend track whether you open them or click.
- We keep an email's content, sealed, only until it is sent. For 35 days after that we keep its kind, time and outcome, with your address as a code made with a secret key, so nobody can flood your inbox. The network that asked for it we keep the same way, for a day.

**Bot check.** When it is on, the cloud web app's sign-in, sign-up and reset pages load Cloudflare Turnstile, which tells people from bots by your IP address and what your browser shows it, and our server sends it your IP address with its answer to check. The apps never load it. [Cloudflare's Turnstile privacy addendum](https://www.cloudflare.com/turnstile-privacy-policy/) says what it does with them.

**Deleting it.** Your account's page deletes the account: you are signed out everywhere, and it is erased 30 days later unless you change your mind. The security records in the list above stay.

## Children {#children}

Maktaba is your household's own server. This website collects nothing about anyone, children included, and what a child watches stays in your home.

## Changes {#changes}

When this policy changes, the date at the top changes with it. Every change to this page is in [its history on GitHub](https://github.com/Hamza-Labs-Core/Maktaba/commits/main/web/packages/website/copy/legal).
