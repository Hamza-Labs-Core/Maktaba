"""The ``public_name`` rules (Epic 50, story 50.37): every home's secure name, a public name
and certificate from Maktaba Cloud with no account, so TVs and AirPlay reach the home on its
network. The pipeline never reads them; they live here because every rules section's schema
(``api/internal/handlers/rules/schema.json``) is generated from one place. The API's
``api:public_name`` loop (core.api) follows them.

``enabled`` starts on; offline (#640) the home asks nothing whatever it says."""

from __future__ import annotations

from dataclasses import dataclass

from .settings import Help, register

__all__ = ["PublicNameConfig"]

GROUP = "A secure name for this home"


@dataclass(frozen=True)
class PublicNameConfig:
    """The home's secure name (rules ``public_name``)."""

    #: ask Maktaba Cloud for a public name and certificate, with no account
    enabled: bool = True


register(
    PublicNameConfig,
    {
        "enabled": Help(
            GROUP,
            "Get a secure name for this home from Maktaba, so TVs and AirPlay can reach it "
            "on your network",
            "The home sends Maktaba its public key and a certificate request, with no "
            "account. Maktaba never sees your library or your addresses.",
        ),
    },
)
