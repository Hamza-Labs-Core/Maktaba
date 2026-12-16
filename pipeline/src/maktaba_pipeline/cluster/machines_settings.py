"""``rules.cluster``: how the machines of a cluster check sign-ins and serve pages (Epic 35
stories 35.9, 35.10), and how a full machine runs on its own copy of the home's database
while the home is away (Epic 37). Read by the APIs (the home's and every full node's); the
pipeline only declares the section so the settings page shows it."""

from __future__ import annotations

from dataclasses import dataclass

from .. import settings

__all__ = ["ClusterMachinesConfig"]


@dataclass(frozen=True)
class ClusterMachinesConfig:
    """Sign-in across machines and what a full node serves for the home."""

    #: after this long without an answer from the home, a node stops asking it per request
    #: (it signs people in and answers them from its own copy of the home's database)
    delegate_unreachable_grace_seconds: int = 30
    #: a node's copy answers for sign-ins with the home away only if it had followed the
    #: home up to this close to when the home was last heard
    offline_copy_max_lag_minutes: int = 10
    #: with the home there, a node reads from its copy only while the copy is this close
    #: behind it (else from the home's database: rights, removals, new videos at once)
    copy_reads_max_lag_seconds: int = 30
    #: a sign-in made on a node while the home is away lasts this long
    offline_session_hours: int = 12
    #: and ends this long after the home answers again
    offline_session_grace_minutes: int = 30
    #: the home keeps this much of its changes for a machine that fell behind; past it the
    #: machine copies the home's database anew
    replica_wal_keep_gb: int = 20
    #: on a home whose database is not Maktaba's own Postgres the machines keep a copy of it
    #: only with this on (such a server may have other decoding plugins than pgoutput)
    copies_on_operator_postgres: bool = False
    #: a node's disk cache for the pictures it fetches from the home (posters, sprites)
    proxy_cache_mb: int = 2048
    #: the cluster link (story 35.16): off, prefer (a machine with a certificate uses it) or
    #: require (the older paths refused)
    link_mode: str = "prefer"
    #: prefer becomes require by itself once every machine held the link for a day
    link_auto_require: bool = True
    #: the data streams one machine may hold open at once
    link_max_streams: int = 32
    #: a machine's open streams wait this long for its control connection to come back
    link_stream_grace_seconds: int = 60
    #: a machine certificate's life (renewed when a third is left)
    tls_cert_days: int = 30
    #: every machine also serves its web pages on 8443 with a cluster-CA certificate (its
    #: web port speaks HTTPS with it in any case, story 35.17)
    tls_web_https: bool = False
    #: what plain HTTP from the network still gets on a machine's web port (story 35.17):
    #: apps (the API and streams, for apps from before HTTPS) or off
    lan_http: str = "apps"


_C = "Machines"
_L = "Cluster link"
settings.register(ClusterMachinesConfig, {
    "delegate_unreachable_grace_seconds": settings.Help(
        _C, "Home unreachable after (s)",
        "A machine that cannot reach the home this long stops asking it for every request: "
        "it answers from its own copy of the home's database instead (sign-in, reading, "
        "playback, TV), and changes wait for the home.",
        minimum=5, maximum=600),
    "offline_copy_max_lag_minutes": settings.Help(
        _C, "Copy current enough to sign in (min)",
        "Every full machine keeps a live, read-only copy of the home's database and runs on it "
        "while the home is away. Its copy answers sign-ins only if it had followed the home up "
        "to this close to when the home was last heard: a copy further behind might not have a "
        "sign-out or a password change made since.",
        minimum=1, maximum=1440),
    "copy_reads_max_lag_seconds": settings.Help(
        _C, "Copy current enough to read from (s)",
        "A full machine reads the library from its own copy of the home's database. While its "
        "copy is further behind the home than this, it reads from the home's database instead "
        "(as long as the home answers), so a change of rights, a removal or a new video shows "
        "at once.",
        minimum=5, maximum=3600),
    "offline_session_hours": settings.Help(
        _C, "Sign-in without the home lasts (h)",
        "Signing in on a machine while the home is away checks the password against the "
        "machine's copy and is valid on that machine only, this long.",
        minimum=1, maximum=720),
    "offline_session_grace_minutes": settings.Help(
        _C, "Then ends after the home is back (min)",
        "Once the home answers again such a sign-in keeps reading and playing this long; a "
        "change asks for a sign-in with the home at once.",
        minimum=0, maximum=1440),
    "replica_wal_keep_gb": settings.Help(
        _C, "Changes kept for a machine behind (GB)",
        "The home keeps this much of its recent changes for a machine whose copy fell behind "
        "(it was off, or away). A machine further behind copies the home's database anew, on "
        "its own.",
        minimum=1, maximum=1024),
    "copies_on_operator_postgres": settings.Help(
        _C, "Copies on a Postgres you run",
        "Off (the default): when the home's database is a Postgres you run yourself, not the "
        "one Maktaba installs, the machines keep no copy of it. On: they do, and a machine's "
        "replication role may then make a slot with any decoding plugin that Postgres has "
        "besides pgoutput (test_decoding, wal2json and the like), which reads every table, "
        "past what is published to that machine: only the home's sweep guards against it, "
        "dropping such a slot within 5 s (its database user needs pg_signal_backend and "
        "REPLICATION for that). Remove those plugins from that Postgres first. Maktaba's own "
        "Postgres has only pgoutput and needs no such rule: there this changes nothing."),
    "proxy_cache_mb": settings.Help(_C, "Picture cache per machine (MB)",
                                    "Posters and sprites a machine fetched from the home.",
                                    minimum=0, maximum=1_048_576),
    "link_mode": settings.Help(
        _L, "Cluster link",
        "How the machines reach the home. prefer: a machine that holds a "
        "certificate from this home talks to it over one encrypted, mutually "
        "authenticated connection (and a separate one per stream); the others use "
        "the older paths. require: the older paths are refused. off: the older "
        "paths only. The home switches from prefer to require by itself once every "
        "machine has held the link for a day (below).", choices=("off", "prefer", "require")),
    "link_auto_require": settings.Help(
        _L, "Switch to require by itself",
        "On: once every approved machine has held its link to the home for 24 hours "
        "without a break, the link becomes required (the Machines page says so). "
        "Set the link back to prefer to stop it."),
    "link_max_streams": settings.Help(
        _L, "Streams per machine",
        "The data streams (TV pulls, release downloads, proxied sockets) one "
        "machine may hold open at once; one more is refused.", minimum=1, maximum=256),
    "link_stream_grace_seconds": settings.Help(
        _L, "Streams outlive a dropped link (s)",
        "When a machine's control connection drops (the home's API restarting), its "
        "open streams keep running this long and carry on with its next connection; "
        "past it they close.", minimum=0, maximum=600),
    "tls_cert_days": settings.Help(
        _L, "Machine certificate life (days)",
        "A machine's certificate from this home's cluster CA lasts this long; the "
        "machine renews it by itself when a third of it is left.", minimum=2, maximum=365),
    "tls_web_https": settings.Help(
        _L, "HTTPS on port 8443 too",
        "Every machine's web port already speaks HTTPS with a certificate from this "
        "home's cluster CA. On: the same pages on port 8443 as well, for addresses "
        "saved with it. Install the CA (Machines page) on a device to open them "
        "without a warning."),
    "lan_http": settings.Help(
        _L, "Plain HTTP from the network",
        "The apps reach this home over HTTPS. apps: plain HTTP from another device "
        "still reaches the API and the streams, for apps released before HTTPS. off: "
        "plain HTTP gets only the page that leads to HTTPS, and the apps' requests "
        "are refused with 'update the app'. This machine itself, and a proxy that "
        "ended HTTPS, are always served.", choices=("apps", "off")),
})  # fmt: skip
