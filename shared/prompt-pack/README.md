# prompt-pack

Reusable prompt fragments and patterns shared across projects.

## long-prompt.md

A realistic, ~1,200-word inference brief: a Q4 product review for a fictional
SaaS product ("Northwind Analytics") with metrics, weekly cohort detail, support
ticket themes, engineering notes, and a "what is missing" section. The prompt asks
for a structured Markdown analysis (executive summary, root causes, recommended
actions, missing data).

Use it with the local-perf tooling to stress-test context-window behavior:

```sh
make local-perf-bench
# or, passing flags through the binary:
bin/local-perf bench --prompt-file shared/prompt-pack/long-prompt.md --max-tokens 256
```

It is also a good starting point for a context-size sweep — the prompt is long
enough (~1,200 words) that prefill cost scales with context size.
