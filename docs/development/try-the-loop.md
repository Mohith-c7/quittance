# Try the closure loop on your own machine

This goes through the whole loop with `quittance dev`: a domain is proven, an exposure is confirmed, fixed, verified and closed, it comes
back, and somebody else checks the evidence offline. It takes about five minutes and needs only what `README.md` lists under
"Local development", and `curl`.

Nothing is prepared or simulated for you. You play the owner of a domain: you publish its record, and you open and close the port that is
checked. The web application has no pages for domains and cases yet, so the steps use the API.

## What the lab is

Quittance checks only host names under a domain that the DNS proves to be yours, and only public addresses. A developer has neither at hand.
With `QUITTANCE_DEV_LAB_DOMAIN`, `quittance dev` therefore starts a name server for one domain on `127.0.0.1`. Its records are in the file
`lab.zone`, which you edit; it is read again for every question. Every name below the domain is this machine unless you say something else.

**The lab is for your own machine only.** The vantage point inside the server then reaches loopback and private networks, which it otherwise
refuses. Everybody who may add findings can use it to look for open ports there, so keep the server on `127.0.0.1`, which is the
default. Every observation carries `netguard: relaxed`, and `quittance verify` warns of it. The lab asks only its own name server: other domains
cannot be checked while it is on. A production binary does not contain it.

## 1. Start

In a first shell, from the root of the repository. The directory is new, so you begin with an empty installation:

```sh
. scripts/env.sh
export QUITTANCE_DEV_LAB_DOMAIN=lab.test
export QUITTANCE_DEV_DIR="$PWD/.cache/lab"
go run -tags dev ./cmd/quittance dev
```

Open <http://127.0.0.1:8080> and set the installation up with the `setup_token` from the log. Name the organisation `lab`; its short name is then
`lab` too.

## 2. Sign in and choose a policy

In a second shell, also from the root of the repository. These functions send a request with your session and read one value out of an answer:

```sh
. scripts/env.sh
url=http://127.0.0.1:8080
session=$(mktemp)
get() { node -e 'let s="";process.stdin.on("data",d=>s+=d).on("end",()=>{let v=JSON.parse(s);for(const k of process.argv[1].split("."))v=v?.[k];console.log(v)})' "$1"; }
api() { curl -sS -b "$session" -X "$1" "$url/api/v1/$2" -H "X-CSRF-Token: ${csrf:-}" -H 'Content-Type: application/json' ${3:+-d "$3"}; }
```

```sh
read -rp 'Email: ' email
read -rsp 'Password: ' password; echo
csrf=$(printf '{"email":"%s","password":"%s"}' "$email" "$password" |
  curl -sS -c "$session" "$url/api/v1/session" -H 'Content-Type: application/json' -d @- | get csrfToken)
unset password
```

The default policy wants two of three vantage points and three clean runs over an hour. The lab has one vantage point, and you want to see the
result now:

```sh
api PUT policy "$(api GET policy | node -e 'let s="";process.stdin.on("data",d=>s+=d).on("end",()=>{
  const {version, policy, quotas} = JSON.parse(s)
  Object.assign(policy, {quorumM: 1, quorumN: 1, closureK: 1, closureMinIntervalSeconds: 0})
  quotas.minCheckSpacingSeconds = 10
  console.log(JSON.stringify({version, policy, quotas}))})')" | get policy.quorumN
```

It prints `1`. Such a policy proves little: one vantage point can be wrong, and nobody contradicts it. It is on the ledger, so a pack shows it.

## 3. Prove the domain

```sh
added=$(api POST domains '{"name":"lab.test"}')
domain=$(get domain.id <<< "$added")
printf '%s. TXT "%s"\n' "$(get record.name <<< "$added")" "$(get record.value <<< "$added")" >> .cache/lab/lab.zone
api POST "domains/$domain/checks" > /dev/null
sleep 15
api GET "domains/$domain" | get domain.proof.checksAllowed
```

It prints `true` when the check has found the record. If not, wait a moment and repeat the last three lines.

## 4. Open a target and report it

The target is a small program that accepts connections on port 8099 of this machine, as a database would that nobody meant to publish:

```sh
open_target() { node -e 'require("net").createServer(s => s.end()).listen(8099, "127.0.0.1")' & target=$!; }
close_target() { kill "$target"; }
open_target
```

```sh
finding='{"target":"shop.lab.test","title":"Database reachable","severity":"high","check":{"kind":"port","port":8099}}'
case=$(api POST findings "$finding" | get case.id)
state() { api GET "cases/$case" | get case.state; }
sleep 15; state
```

`confirmed`: the vantage point has connected. Files of nuclei can be uploaded too, with `POST /api/v1/findings/nuclei`; see `docs/api/openapi.yaml`.

## 5. Claim a fix that is none, then fix it

An action names the version of the case that you have seen, so that nobody acts on something else than they saw:

```sh
claim_fix() { api POST "cases/$case/fix-claims" "{\"version\":$(api GET "cases/$case" | get case.version)}" | get case.state; }
claim_fix; sleep 20; state
```

`verifying`, and then `confirmed` again, because the port is still open. Now close it:

```sh
close_target
claim_fix; sleep 20; state
```

`closed_verified`.

## 6. The exposure comes back

A closed case is checked again every day. A new finding makes that happen at once:

```sh
open_target; sleep 1
api POST findings "$finding" > /dev/null
sleep 20; state
api GET "cases/$case" | get case.stateChange.event
```

`confirmed` and `regression`. Fix it again:

```sh
close_target
claim_fix; sleep 20; state
```

## 7. Hand over the evidence

```sh
period() { node -p 'const h=3600e3,n=Date.now();JSON.stringify({from:new Date(n-24*h).toISOString(),to:new Date(n).toISOString()})'; }
pack=$(api POST packs "$(period)" | get id)
api GET "packs/$pack/download" > .cache/lab/pack.json
fingerprint=$(api GET ledger/keys | get items.0.fingerprint)
go run ./cmd/quittance verify .cache/lab/pack.json --trusted-key "$fingerprint"
```

It ends with exit code 0 and prints `VERIFIED`, two closures, the first of them reopened, and a warning of the relaxed checks. Change any character of an
envelope in the file and it fails. On a real installation the operator reads the fingerprint with `quittance key` and gives it to the recipient on
another way than the pack.

## Clean up

Stop the server with Ctrl+C, close the target if it is open, and delete `.cache/lab`.
