# AGENTS.md

## Lessons

Agents write the code, and Josh learns it afterwards. Lessons never hold up a
pull request, a merge or a deployment.

- `docs/design-decisions.md` lists the stage 1 lessons. Each one teaches the
  actual code on `main`.
- Josh starts a lesson with `/mattpocock-skills:teach`, run from
  `C:/Users/josh/Documents/programming/gym-tracker-watcher-lessons`. Only Josh
  can start it.
- A lesson is complete when Josh gets a perfect score and finishes one small
  hands-on task, such as changing the Go code or fixing a pod the agent broke.
  Josh can retry as often as needed, with new questions each time.
- Lessons, scores and wrong answers stay in the lessons folder, which is never
  pushed. Never put them in this repo or its pull requests.

## Agent skills

### Issue tracker

Issues and specs live in this repo's GitHub Issues, managed with the `gh` CLI. See `docs/agents/issue-tracker.md`.

### Triage labels

The repo uses the five default triage labels: `needs-triage`, `needs-info`, `ready-for-agent`, `ready-for-human` and `wontfix`. See `docs/agents/triage-labels.md`.

### Domain docs

The repo is single-context, with one `GLOSSARY.md` and `docs/adr/` at the root. See `docs/agents/domain.md`.
