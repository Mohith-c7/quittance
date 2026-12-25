# Try the closure loop on your own computer

You start Quittance on a Windows computer, prove a domain, bring in a finding, claim a fix that is none, fix it for real, see the case close, see
it open again, and check the evidence without the server. You need no knowledge of Go or PostgreSQL. It takes about 15 minutes. The first start needs
several more, and the internet.

## What is a lab here, and what is real

**Real:** the server, its database, the screens, the checks, the signatures, the ledger, the waiting times and the check of the pack. Nobody has
prepared a result. If you skip a step, the case does not close.

**A lab:**

- Quittance checks only host names of a domain that the DNS proves to be yours, and only public addresses. You need neither here. A small name server
  on your computer answers for the domain `lab.test`, and every name below it is your computer. You edit its records in a text file.
- The website with the mistake is a small program that you start and stop.
- One vantage point does all checks. A real installation has several in different networks, and more than one has to agree. Several on one computer
  would see the same and prove nothing more, so the lab has none. The screens say **Single vantage point** wherever this matters.
- The vantage point may reach your own computer, which it otherwise refuses. The screens say **Relaxed network rules** beside what it
  saw. The page of a pack does not say it yet, but the check of the pack warns of it.

Only your own computer can open this Quittance. Do not change that: whoever may add findings to it can look for open ports in your network.

## 1. Start

Install three programs, if you do not have them:

- Node.js 22.22.2 or later, from <https://nodejs.org>
- Go, from <https://go.dev/dl/>
- pnpm, which comes through Node.js. Open a new terminal after installing Node.js, type this and press Enter:

  ```
  npm.cmd install --global pnpm@10.12.4
  ```

  Write `npm.cmd` and not `npm`: PowerShell does not run the latter unless somebody has allowed scripts on the computer.

Then open the folder of Quittance and double-click `try-quittance.cmd`. In a terminal, type `.\try-quittance` in that folder.

If something is missing, the window says what it is and how to get it. Otherwise it builds the program and ends with:

```
Quittance runs, for this computer only.

  Open in your browser    http://127.0.0.1:8080
  Setup token             ...

  The zone of the lab     ...\.cache\lab\lab.zone
  The test target         ...\scripts\lab\test-target.cmd
  The findings file       ...\scripts\lab\findings.jsonl
```

Leave the window open. You need its last three lines later. *The first start takes about 3 minutes, a later one about 20 seconds.*

## 2. Set up

1. Open <http://127.0.0.1:8080>. You see **Set up Quittance**.
2. Copy the setup token from the window. Choose a name for the organisation, such as `Lab`, and enter your name, an email address and a password. No
   email is sent. Press **Set up and sign in**.

You see **Cases**, which is empty, and the first steps. **Add a domain** comes after step 3. You need no second vantage point: step 3 makes the
one of the lab enough. *1 minute.*

## 3. Allow one vantage point to decide

By default two of three vantage points must agree, and the clean runs must span an hour. The lab has one vantage point, and you do not want to wait
an hour.

1. Open **Settings**, then **Policy**, and press **Change the policy**.
2. Set **Must agree** to `1` and **Take part in a run at most** to `1`.
3. Set **The clean runs span at least** to `0`.
4. Set **Time between two checks of a host name** to `10`, and its unit to seconds.
5. Press **Review the change**. The review says that every result will be marked **Single vantage point**. Tick **I want one vantage point to decide
   alone** and press **Change the policy**.

You see the policy with the sentence **One vantage point decides alone.** Such a policy proves little, because nobody can contradict the one vantage
point. The change is on the ledger, so whoever checks a pack sees it. *1 minute.*

## 4. Prove the domain

1. Open **Domains** and press **Add a domain**. Enter `lab.test` and press **Add the domain**.
2. You see **Prove that you control lab.test** and a record with a name and a value. Press **Check now** without creating the record. After some seconds
   you see **No name server has the record.** Nothing is believed that the DNS does not show.
3. Open the file `lab.zone`, whose place the window from step 1 shows, with Notepad. Add a line at the end, with the value from the page between the quotes, and
   save the file:

   ```
   _quittance-challenge TXT "quittance-challenge=..."
   ```

4. Press **Check again**. If the page says that no check was started, wait some seconds and press it again.

You see **lab.test is proven until** a date in 30 days. *2 minutes.*

## 5. Add the host name

On the same page press **Add a host name**, enter `shop.lab.test` and press **Add the host name**. You see it in the list. *Some seconds.*

## 6. Make the mistake, and report it

1. Double-click `scripts\lab\test-target.cmd`. A second window opens and says **OPEN**. This is a website that shows its Git configuration to
   everybody. You can see it yourself on <http://127.0.0.1:8099/.git/config>.
2. In Quittance open **Cases** and press **Import findings**. Choose the file `scripts\lab\findings.jsonl` and press **Upload the file**. It is the result of a
   scanner that found this mistake. You see **1 of 1 line was accepted**.
3. Press **Show the open cases**, then the case **Git Configuration - Detect**, then **Open full case**.

Quittance does not believe the scanner. It looks for itself, and after about 10 seconds you see **Confirmed** and **Your move: claim the fix**. Below
**What each vantage point saw** is what it saw, with a valid signature. *1 minute.*

## 7. Claim a fix that is none

Change nothing on the website. Press **Claim fix**, and in the form **Claim the fix**.

The case goes to **Verifying**. After about 10 seconds it is back at **Confirmed** and says why: **The last fix did not work. A quorum still saw the
exposure.** *Half a minute.*

## 8. Fix it for real

1. Go to the window of the website and press Enter. It says **FIXED**.
2. In Quittance press **Claim fix again**, and in the form **Claim the fix**.

You see the clean runs come in: **1 of 3 clean runs**, then 2, then 3. Only then the case is **Closed, verified**. *One and a half minutes, most of it
before the third run: Quittance waits a minute longer than the policy asks before the run that can close a case.*

## 9. The mistake comes back

1. Go to the window of the website and press Enter. It says **OPEN** again.
2. Quittance checks a closed case once a day. A new finding makes it look at once: import `findings.jsonl` again as in step 6. The page says that
   the finding was joined to the case that exists already.
3. Wait about 10 seconds, press **Show the open cases**, and open the case as before. If no case is open yet, wait: the
   list follows the checks by itself.

It is **Confirmed**, and says **Reopened. The case was closed as verified, and then a quorum saw the exposure again.** The closure
stays on the record. *1 minute.*

## 10. Hand over the evidence

1. At the end of the page of the case press **Export a pack from** and the date. The days are filled in. Press **Create the pack**.
2. Press **Download the pack**. The file goes to your folder for downloads.
3. Press **Copy** below **Check it offline**.
   The name of the file ends with the beginning of its digest, so the command finds this pack and no older one in the folder.
4. Double-click `scripts\lab\check-pack.cmd`. A window opens in your folder for downloads. Paste the command with a right click and press Enter.

You see **VERIFIED**, then the warnings about the lab, and one closure that says **REOPENED**. This check needs no server and no internet. You can stop Quittance
first and it still works.

Now open the downloaded file with Notepad. Find the word `chain`, change one digit in the first long number after it, for example a 1 to a 2, and save. In
the window of the check press the arrow up key and then Enter. You see **VERIFICATION FAILED** and which entry is not the one that was signed. To see it pass again, delete the changed file first, and then download the pack once
more. *2 minutes.*

In real use the recipient must have the fingerprint after `--trusted-key` from you, and not from the message with the pack.

## Stop, go on, start afresh

- **Stop:** press Ctrl+C in the window of Quittance, and in the window of the website. Your data stay.
- **Go on:** start `try-quittance.cmd` again. Sign in with your email address and password.
- **Start afresh:** stop Quittance and delete the folder `.cache\lab`. This deletes the organisation, its cases, its ledger and its keys for good.

If port 8080 is in use, the window says so. `.\try-quittance 8081` in a terminal uses another port. The address in the text above changes with it.

One browser can be signed in to only one Quittance on this computer. The port makes no difference to the cookie of the sign-in, so signing in to a
second one ends the session in the first. Use another browser or a private window for the second.

## For engineers: the same with curl

This needs what `README.md` lists under "Local development", and `curl`. All commands are for Bash, from the root of the repository. `quittance dev` starts
the lab if `QUITTANCE_DEV_LAB_DOMAIN` is set, and `try-quittance.cmd` does nothing else after building. A production binary does not contain the lab. The lab
asks only its own name server, so other domains cannot be checked while it is on.

`bash scripts/e2e.sh --lab` goes through the screens above in a browser, against the real server, in about five minutes.

### 1. Start

In a first shell, from the root of the repository. `.cache/lab` also holds the data of `try-quittance.cmd`: delete it first to begin with an empty
installation.

```sh
. scripts/env.sh
export QUITTANCE_DEV_LAB_DOMAIN=lab.test
export QUITTANCE_DEV_DIR="$PWD/.cache/lab"
go run -tags dev ./cmd/quittance dev
```

Open <http://127.0.0.1:8080> and set the installation up with the `setup_token` from the log. Name the organisation `lab`; its short name is then
`lab` too.

### 2. Sign in and choose a policy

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

### 3. Prove the domain

```sh
added=$(api POST domains '{"name":"lab.test"}')
domain=$(get domain.id <<< "$added")
printf '%s. TXT "%s"\n' "$(get record.name <<< "$added")" "$(get record.value <<< "$added")" >> .cache/lab/lab.zone
api POST "domains/$domain/checks" > /dev/null
sleep 15
api GET "domains/$domain" | get domain.proof.checksAllowed
```

It prints `true` when the check has found the record. If not, wait a moment and repeat the last three lines.

### 4. Open a target and report it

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

### 5. Claim a fix that is none, then fix it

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

### 6. The exposure comes back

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

### 7. Hand over the evidence

```sh
period() { node -p 'const h=3600e3,n=Date.now();JSON.stringify({from:new Date(n-24*h).toISOString(),to:new Date(n).toISOString()})'; }
pack=$(api POST packs "$(period)" | get id)
api GET "packs/$pack/download" > .cache/lab/pack.json
fingerprint=$(api GET ledger/keys | get items.0.fingerprint)
go run ./cmd/quittance verify .cache/lab/pack.json --trusted-key "$fingerprint"
```

It ends with exit code 0 and prints `VERIFIED`, two closures, the first of them reopened, and a warning of the relaxed checks. Change any character of
a signed payload or of a signature in the file and it fails. On a real installation the operator reads the fingerprint with `quittance key` and gives it to the recipient on
another way than the pack.

### 8. Clean up

Stop the server with Ctrl+C, close the target if it is open, and delete `.cache/lab`.
