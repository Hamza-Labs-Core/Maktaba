# Story 58.19 — Roku: reaching an unlinked home by pinning its CA

> Epic 58 · Phase 4 · Depends on: 58.12, Epic 35 story 35.17 · Needed by: —
>
> **Status:** stub, not started.

## Why

Since Epic 35 story 35.17, a home answers its API over HTTPS only, with a certificate from its
own cluster CA. The Roku channel trusts only the system's roots, so it reaches a home only by an
HTTPS name with a public certificate (the secure name of Epic 50 story 50.37, the direct name of
story 50.15, or the relay). A home with no such name shows *Turn on this home's secure name*, and
one whose name the router refuses shows *Your router blocks this home's name* (story 35.17 EC5).

Unlike Tizen and webOS web apps, a Roku channel can choose the certificates it trusts:
`roUrlTransfer.SetCertificatesFile` and `roHttpAgent.SetCertificatesFile` take a PEM file, which
can be one the channel wrote to `tmp:` or `cachefs:`. The channel can therefore pin the home's
CA as the Android and Apple apps do.

## Description

- Adding a home found on the network or typed: the channel reads `GET /api/cluster/ca.crt` over
  plain HTTP (still served, story 35.17 AC4), computes the home's code itself (story 35.17 D5)
  and shows it to compare with the home's Settings → Account, in English and Arabic.
- *It matches* stores the CA's SHA-256 and PEM beside the home's saved address (`store.brs`),
  per home (story 35.17 D6). The channel then talks to `https://<address>:<port>` with a
  certificates file that holds the stock bundle and that CA, for its API Task, the Poster agent
  and the Video node.
- A CA that changes at a pinned address asks again, as story 35.17 EC2 says.
- The secure-name and router screens of story 35.17 EC5 then offer this as their first way.

## Open questions

- Whether `roHttpAgent` on the scene and the Video node accept a certificates file written at
  run time on every supported Roku OS, or only one packaged with the channel.
- Whether a certificate for a raw IP address (the home's LAN address, with no name) passes
  Roku's host check.

## Test cases

To be written with the story: brs-engine for the code and the store; a device checklist row in
58.16 for the TLS handshake against a home's own CA.
