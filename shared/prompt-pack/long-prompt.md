# Q4 Product Review — Inference Brief

You are a product analyst preparing a quarterly review of a small SaaS product
called **Northwind Analytics**. The team needs your analysis before the Q1 planning
meeting. Use the data below. Where numbers are ambiguous, say so and state your
assumption rather than inventing a figure.

## Product snapshot

- **What it does**: self-serve analytics dashboard for mid-market SaaS teams.
- **Stage**: pre-1.0, ~340 paying customers, ~1,800 total seats.
- **Pricing**: $49/seat/month (annual), $59/seat/month (monthly).
- **Team**: 6 engineers, 2 product/design, 1 support lead, 1 growth marketer.

## Q4 metrics

| Metric | Q3 | Q4 | Note |
| --- | --- | --- | --- |
| New customers | 62 | 78 | +26% |
| Churned customers | 21 | 34 | +62% |
| MRR | $118k | $141k | +19% |
| Net revenue retention | 108% | 97% | declined |
| Support tickets / month | 140 | 210 | +50% |
| P1 incidents | 2 | 6 | 3x |
| Time-to-first-dashboard | 3.1 min | 4.8 min | degraded |

## Q4 narrative

Growth was real but quality was not. The headline numbers (new customers, MRR)
look strong, but the underlying health indicators moved the wrong way:

- Churn doubled in the last six weeks of the quarter. The churned cohort
  skews to customers who signed up in weeks 1–3 of the quarter.
- Support tickets are up 50%, concentrated in two themes:
  - **"Dashboard loads slowly"** — 60% of tickets. Latency is worse on
    customers with more than 500 seats.
  - **"Export fails"** — 25% of tickets. Fails for customers on the
    monthly plan only.
- P1 incidents jumped from 2 to 6. Two of the six are duplicates of the same
  bug (a scheduler misfire on customer workspaces >500 seats).
- Time-to-first-dashboard degraded from 3.1 to 4.8 minutes. The team has
  not identified a root cause.

## Engineering notes

- A new caching layer shipped in week 3 of the quarter. It improved
  read latency for dashboards <500 seats but has a known interaction with
  the scheduler that causes the P1 misfires on large workspaces.
- The export failure is traced to a monthly-plan rate limit that was added
  in week 4 but never rolled out to the staging environment, so QA never
  caught it.
- The onboarding flow was redesigned in week 2. The redesign reduced
  drop-off in week 1 but increased drop-off in week 2 — the new step asks
  for a data source that most customers do not have access to yet.


## Weekly cohort detail (weeks 1–13 of Q4)

Customers are tracked by signup week. Churn and support are reported per week.

| Week | Signups | Churned (this week) | Cumulative churned | Support tickets | P1 incidents | Dashboard p95 latency (ms) | Time-to-first-dashboard (min) |
| --- | --- | --- | --- | --- | --- | --- | --- |
| W1 | 18 | 0 | 0 | 28 | 0 | 620 | 3.0 |
| W2 | 14 | 1 | 1 | 31 | 0 | 640 | 3.2 |
| W3 | 16 | 2 | 3 | 42 | 2 | 680 | 3.4 |
| W4 | 15 | 3 | 6 | 48 | 2 | 760 | 3.9 |
| W5 | 12 | 4 | 10 | 54 | 1 | 810 | 4.2 |
| W6 | 11 | 5 | 15 | 62 | 1 | 860 | 4.6 |
| W7 | 8 | 5 | 20 | 68 | 0 | 890 | 4.9 |
| W8 | 6 | 6 | 26 | 74 | 1 | 910 | 5.1 |
| W9 | 4 | 4 | 30 | 78 | 0 | 930 | 5.2 |
| W10 | 3 | 2 | 32 | 72 | 0 | 940 | 5.3 |
| W11 | 2 | 1 | 33 | 68 | 0 | 950 | 5.4 |
| W12 | 1 | 1 | 34 | 66 | 0 | 960 | 5.5 |
| W13 | 1 | 0 | 34 | 64 | 0 | 970 | 5.6 |

## Support ticket themes (sampled)

- "Dashboard loads slowly" (60% of tickets): "My 900-seat workspace takes 6+ seconds
  to load the main view." "p95 is 3s+ for the enterprise plan."
- "Export fails" (25% of tickets): "Monthly plan export returns 429." "Exports
  work on annual plan but fail on monthly."
- "Onboarding broken" (10% of tickets): "The data-source step asks for a connection
  I don't have access to."
- "Other" (5%): minor UI issues and billing questions.

## Engineering notes (continued)

- The caching layer (shipped week 3) reduced p95 latency for <500-seat workspaces
  from ~1100ms to 680ms. For >500-seat workspaces, p95 actually increased to 910ms
  at worst. The regression is concentrated in workspaces >500 seats.
- The scheduler misfire bug causes dashboards to reload 3–5 times on first view.
  The P1 duplicates are the same root cause: a worker pool exhaustion on the
  scheduler when a workspace >500 seats is created.
- The export rate limit was added in week 4 but never rolled out to staging. The
  staging environment never exercised the monthly-plan rate limit, so QA never
  saw the 429s.
- The onboarding redesign (week 2) reduced week-1 drop-off from 22% to 14% but
  increased week-2 drop-off from 9% to 19%. The new step asks for a data source
  that most customers do not have access to yet — the support tickets confirm this.
- The churn cohort (weeks 1–3 signups) is not representative of the full quarter:
  the week-1 cohort churned at ~5%, week-2 at ~7%, week-3 at ~10%. The week-4
  cohort churned at ~2%.

## What is missing

- No churn reason codes. Support tickets suggest quality, but we have no
  churn survey.
- No seat-level detail for the churned cohort. We do not know if the churned
  customers were <500 seats or >500 seats.
- No detail on the P1 incidents: which customers were affected, how long they
  were degraded, and whether they were all >500-seat workspaces.
- No revenue detail for the churned customers — we do not know if the churn
  drove MRR down.

## What you need to do

1. Summarize the state of the product in 5 bullets, distinguishing growth
   from health.
2. Identify the three most likely root causes of the churn spike and rank
   them by confidence, with evidence.
3. Recommend three actions the team should take in the next two weeks, and
   say which of them you would start with.
4. Note what is missing from this data and what you would need to confirm
   your ranking.

Format your answer as Markdown with four sections: **Executive summary**,
**Root causes**, **Recommended actions**, **Missing data**. Keep each section
concise — no more than 250 words per section. Do not invent numbers.
