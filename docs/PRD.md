# What is built

24 December 2026 · How: [ARCHITECTURE.md](ARCHITECTURE.md) · In what order: [BACKLOG.md](BACKLOG.md) · Why: [DECISIONS.md](DECISIONS.md)

**In one sentence:** a transport company sees where its vehicles are and at what temperature the cargo travels, and can trust what it sees.

**The promise that is not broken:** the system never presents an old, doubtful or lost datum as if it were current and correct.

---

## 1. For whom

| Persona | Needs | Does not need |
|---|---|---|
| **Fleet manager** (the customer) | See position and temperature, receive a useful notice, prove what happened | Configure the GPS |
| **Owner of someone else's trailer** | See the temperature of their sensor. Position, only with permission | See the rest of the fleet |
| **Installer** | Know whether the sensor works before leaving | See the history |
| **Support** (the platform) | Enter with a written reason and leave a trace | Modify customer data |

First market: Algeria. Languages: French, Arabic and English.

---

## 2. The three scopes

| | **Milestone 1** | **Pilot** | **Sellable** |
|---|---|---|---|
| **Question it answers** | Does the whole chain work? | Does it hold up with a real customer? | Does anyone pay for it? |
| **GPS** | Simulated | Real | Real |
| **Where it runs** | Your computer | Two servers in Algeria | Same |
| **Who uses it** | You | One customer, with support | Several customers |
| **Blocked by** | Nothing | Real GPS and EYE | Pilot and ARPCE authorisation |

One scope does not start until the previous one meets its exit criterion.

---

## 3. Milestone 1: the whole chain, locally

> simulator → reception with ACK after saving → decoder → database → isolated API → map and sensor → one rule with its alert

### In

| # | Feature | Acceptance |
|---|---|---|
| 1 | Simulator with several GPS devices and sensors | Reproduces network outage, sensor error, repeats and pings |
| 2 | Teltonika 8E reception over TCP | Everything acknowledged is saved, also after a sudden cut |
| 3 | Temperature and position per asset | Each datum carries measurement time and arrival time |
| 4 | Sign in and sign out | Revocable 30-day session |
| 5 | List, map and card in FR, AR and EN | The temperature is read without tapping anything. The list works without a map |
| 6 | One rule: temperature out of range | 10 min to open, 10 min to close, 0.5 °C margin |
| 7 | Alert inside the application | "I'm on it" saves who and when |
| 8 | Two companies at once | Neither sees anything of the other, by any path |

### Out
Email and SMS, second factor, export, geofences, trips, reports, customer registration by screen, Codec 8, humidity and door, cloud servers.

### Done when
A single command starts everything with 10 GPS devices and 2 companies and checks, without intervention:
1. Zero acknowledged data lost after stopping the database and after killing reception.
2. Two hours without network: history is completed and current state does not go backwards.
3. A 30 min cold break produces **one** alert; a door open 3 min, **none**.
4. Company B receives "does not exist" when asking for anything from company A.

---

## 4. Pilot: a real customer

**Prerequisite, non-negotiable:** the nine [tests with the real GPS](QUESTIONS.md#3-what-still-needs-testing). If the GPS does not resend what is not acknowledged to it, the central guarantee falls.

| Area | What is added |
|---|---|
| **Devices** | Codec 8, humidity, battery, door (magnet) and movement. Sensor registration that does not close without a real reading. An IMEI in two places raises a notice |
| **Position** | A trailer without GPS takes the position of the GPS that hears its sensor, marked as derived |
| **Notices** | Email with retries and no repeats. "No data" and grouping by cause |
| **Accounts** | Second factor for administering and exporting. Screen to see and close sessions |
| **Customer** | Registration with verified identity **before** activating the service ([legal detail](SECURITY.md#7-personal-data-and-obligations-in-algeria)) |
| **Operations** | Second server, daily backup, rehearsed restore, external monitoring |
| **Corrections** | Move readings if a sensor was linked to the wrong asset. See which bytes a figure comes from |

**Done when** 30 days in a row pass without losing an acknowledged datum, with a rehearsed restore and a user who handles an alert unaided.

---

## 5. Sellable

History with periods, trips, geofences, PDF and Excel reports with gaps visible, export for ARPCE and pharmacy profile (5 years of temperature).

**Done when** a paying customer accepts the report as proof of what happened.

---

## 6. Out, until someone pays for it

Video and microphone (**prohibited** by the Algerian tender), engine cut-off, native app, white label, active distributors, other GPS manufacturers, artificial intelligence, more than one country.

The label "EN 12830" is not used: this sensor does not have it demonstrated.

---

## 7. Quality limits

| Measure | Limit | Status |
|---|---|---|
| Acknowledged data lost | 0 | Tested with simulator |
| Data from another company visible | 0 | Tested in the database |
| False notices because of an outage of ours | 0 | Tested in the rules engine |
| List visible at 1 Mbit/s | 3 s | Decided without testing |
| Initial code, no map | 150 KB compressed | Decided without testing |
| Catch-up after 2 h outage | 15 min | Calculated up to 5,600 devices |
