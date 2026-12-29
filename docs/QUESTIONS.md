# Questions and open items

24 December 2026 · **None of this blocks starting task H1-01.** When one is closed, its answer moves to [DECISIONS.md](DECISIONS.md).

1. [Only you can decide](#1-only-you-can-decide) · 2. [Missing files](#2-missing-files) · 3. [What still needs testing](#3-what-still-needs-testing) · 4. [Third parties](#4-third-parties)

---

## 1. Only you can decide

### Soon

| # | Question | I recommend | In the meantime |
|---|---|---|---|
| **P-1** | **Which GPS do you have, and how many sensors?** | Tell me now: it unlocks the real tests | Simulator |
| **P-3** | Android or a PC with Bluetooth to see the EYE? | Either one. On iPhone the MAC is not visible | — |

### Before the pilot

| # | Question | I recommend | Why |
|---|---|---|---|
| ~~**P-4**~~ | **Closed by [DL-42](DECISIONS.md):** 90-day absolute cap from sign-in; 30-day inactivity expiry kept | — | Tests in H1-04 |
| ~~**P-5**~~ | **Closed by [DL-42](DECISIONS.md):** second factor always for support, including reads, valid 12 h | — | Tests in H1-04 |
| ~~**P-6**~~ | **Closed by [DL-42](DECISIONS.md):** shared data starts at `valid_from` by measurement time | — | Tests in H1-04 |
| **P-7** | Do the alerts work the same in pharmacy and food? (S-10) | With pilot data | The inactivity expiry and 12 h second factor are settled in DL-42 |
| **P-8** | Who will be the data protection officer? | Ask an adviser whether it is required | Law 25-11, art. 41 bis |

### Before the first paying customer

| # | Question | I recommend |
|---|---|---|
| **P-9** | Who maintains this if you cannot? | A second person with access and the manual. The tender requires 24/7 service (annex D, art. 21.3) |
| **P-10** | How long is data kept for those who do not pay? | 60 days and notice. Today: no limit |
| **P-11** | Does a distributor see its customers without their permission? | No: each customer authorises it. Needed before turning on the hierarchy |
| **P-12** | **Decision services beyond telemetry — delivery planning, installer/maintenance scheduling, calibration planning, inventory allocation ([CUOPT_COLAB.md](CUOPT_COLAB.md) §7.2, DL-49) — in scope at all?** | **Not now.** Telemetry sells first; each catalog service needs its own decision (successor P/DL) and data model first; only then spike CPU vs GPU on fictitious data behind a port, outside the gate | Today there is no orders/jobs model to optimize, and Colab can never hold customer data (DL-16) |

---

## 2. Missing files

| File | Situation | Effect |
|---|---|---|
| **Input ZIP** | It was not there. I worked with the 98 files in the workspace | None |
| **`AGENTS.md`** | It was not there. **That is why `AGENTS_AUDIT.md` does not exist**: I have not invented its content | The new [AGENTS.md](../AGENTS.md) is mine. If you provide the old one, I will compare them |
| **`Dossier_Teltonika_EYE_GPS.pdf`** | It was not there | What is said about it remains unverified (S-05) |

---

## 3. What still needs testing

### Requires hardware, in this order

| # | Test | If it goes wrong |
|---:|---|---|
| 1 | Model, firmware and memory. The EYE asks for Codec 8E and firmware 03.27.07 or later | Another GPS |
| 2 | **Without ACK, with parameter 1004 = 1:** does it resend?, when?, the same bytes? | **The no-data-loss guarantee falls** |
| 3 | After a `00`: does it keep the data?, when does it retry? | Accept unknown IMEIs into quarantine |
| 4 | 2 h without network: arrival order and batch size. By default it sends the newest first | Adjust the wait before evaluating late data |
| 5 | EYE in MAC mode: values, errors and what happens when it is moved away | Review the decoder |
| 6 | **EYE in the closed, loaded trailer, with the GPS in the cab** | GPS in the trailer; changes the cost |
| 7 | Is the slot configuration read remotely? | Manual check |
| 8 | Name mode with parameter 15 and two trailers together | Maximum 4 sensors |
| 9 | GPS at rest: does it keep reading?, how much data does it use? | False "no data" |

Factory values matter: *Open link timeout* 300 s, *Response timeout* 30 s, *ACK Type* 1. **Write them down before changing anything.**

### Decided without testing

| What | When it is tested |
|---|---|
| `<bdi>` in Chrome, Firefox and Safari | H1-16 |
| MapLibre Arabic labels | H1-19 |
| Everything about the API, processes and React interface | Its task |
| Frames with four sensors: how much the rate drops | H1-09 |
| Second server, backups and restore | Pilot |
| The Arabic in the texts: I wrote it | Native speaker, before the pilot |
| Accessibility with a screen reader | Before the pilot |
| `mise install` on a clean machine | At the first clone with mise installed |
| Windows and macOS | Not the project environment: programming is on Fedora 45 (DL-39) |

---

## 4. Third parties

| To whom | Question | What it changes |
|---|---|---|
| **ARPCE** | Does the software provider need its own authorisation? | Whom to sell to first |
| **ARPCE** | Do GPS TLS and web TLS need a procedure? | Channel security |
| **ARPCE** | Does decision 03/2026 require keeping the NIN and separating the subscriber database? That is how I read it | Customer onboarding |
| **ARPCE** | GPS homologation. I could not locate the current text | Importing them |
| **Legal adviser** | Is the temperature history a "document" to keep for 5 years? Is there a regulation for the access log? | Time limits |
| **Operator** | M2M SIM price and private network (APN) | Cost and GPS authentication |
| **Pharmaceutical distributor** | Is a sensor without EN 12830 valid? | Sell to pharmacy or not |
