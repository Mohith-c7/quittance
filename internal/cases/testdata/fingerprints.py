"""Writes fingerprints.json: test vectors for docs/architecture/finding-mapping.md, section 5.

It was written from the document and shares nothing with the Go code. Run it with Python 3.8 or later:

    python internal/cases/testdata/fingerprints.py
"""

import hashlib
import json
import pathlib
import re

ORG = "0192f0c1-2d3e-7a4b-8c5d-6e7f80910a1b"
OTHER_ORG = "0192f0c1-2d3e-7a4b-8c5d-6e7f80910a1c"
PORT_22 = '{"port":22,"controlPorts":[80,443]}'
GIT = (
    '{"scheme":"https","port":443,"path":"/.git/config","expectStatus":[200],"matcher":{"id":"git-config",'
    '"kind":"regex","pattern":"\\\\[(core|credentials)\\\\]"},"controlPorts":[80]}'
)


def lp(text):
    data = text.encode("utf-8")
    return len(data).to_bytes(4, "big") + data


def digest(*fields):
    return hashlib.sha256(b"".join(lp(f) for f in fields)).hexdigest()


def mapped(name, org, hostname, recipe, version, params):
    return {
        "name": name, "org": org, "hostname": hostname, "recipe": recipe, "version": version, "params": params,
        "sha256": digest("v1", org, hostname, recipe, str(version), params),
    }


def unverifiable(name, org, hostname, source, rule, title, port=0):
    normalised = re.sub(r"\s+", " ", title.lower()).strip()
    return {
        "name": name, "org": org, "hostname": hostname, "source": source, "rule": rule, "title": title, "port": port,
        "sha256": digest("v1u", org, hostname, source, rule, normalised, str(port)),
    }


vectors = {
    "mapped": [
        mapped("port", ORG, "www.example.com", "tcp.port_open", 1, PORT_22),
        mapped("git config", ORG, "www.example.com", "http.path_exposed", 1, GIT),
        mapped("other organisation", OTHER_ORG, "www.example.com", "tcp.port_open", 1, PORT_22),
        mapped("other version", ORG, "www.example.com", "tcp.port_open", 2, PORT_22),
        mapped("boundary between host name and recipe, a", ORG, "www.example.com", "tcp.port_open", 1, "{}"),
        mapped("boundary between host name and recipe, b", ORG, "www.example.comt", "cp.port_open", 1, "{}"),
        mapped("boundary between version and parameters, a", ORG, "www.example.com", "tcp.port_open", 1, "1{}"),
        mapped("boundary between version and parameters, b", ORG, "www.example.com", "tcp.port_open", 11, "{}"),
    ],
    "unverifiable": [
        unverifiable("plain", ORG, "www.example.com", "nuclei", "ssl-issuer", "Detect SSL Certificate Issuer", 443),
        unverifiable("other port", ORG, "www.example.com", "nuclei", "ssl-issuer", "Detect SSL Certificate Issuer", 8443),
        unverifiable("no port", ORG, "www.example.com", "nuclei", "ssl-issuer", "Detect SSL Certificate Issuer"),
        unverifiable("boundary between title and port, a", ORG, "www.example.com", "nuclei", "x", "tls 1", 23),
        unverifiable("boundary between title and port, b", ORG, "www.example.com", "nuclei", "x", "tls 12", 3),
        unverifiable("manual", ORG, "www.example.com", "manual", "", "Open redirect on the login page"),
        unverifiable("non-ASCII title", ORG, "xn--bcher-kva.example", "nuclei", "x", "\u00dcBER\u00a0 \u00c9tat"),
        unverifiable("empty title", ORG, "www.example.com", "nuclei", "x", ""),
        unverifiable("boundary between rule and title, a", ORG, "www.example.com", "nuclei", "ab", "c"),
        unverifiable("boundary between rule and title, b", ORG, "www.example.com", "nuclei", "a", "bc"),
        unverifiable("boundary between source and rule, a", ORG, "www.example.com", "api:x", "y", "t"),
        unverifiable("boundary between source and rule, b", ORG, "www.example.com", "api:xy", "", "t"),
    ],
}

target = pathlib.Path(__file__).with_name("fingerprints.json")
target.write_text(json.dumps(vectors, indent=1) + "\n", encoding="utf-8", newline="\n")
