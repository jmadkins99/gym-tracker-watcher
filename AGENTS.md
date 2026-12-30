# AGENTS.md

## Learning gate

Agents write the code, and Josh learns it before it lands. For every stage 1
pull request listed in `docs/design-decisions.md`:

1. Open the pull request, but do not merge or deploy it.
2. Propose `/mattpocock-skills:teach`, run from
   `C:/Users/josh/Documents/programming/gym-tracker-watcher-lessons`, for a
   lesson on that pull request's actual code. Only Josh can start it.
3. The gate is passed when Josh gets a perfect score and finishes one small
   hands-on task, such as changing the Go code or fixing a pod the agent broke.
   Josh can retry as often as needed, with new questions each time.
4. Comment "Gate passed" on the pull request, then merge.

Lessons, scores and wrong answers stay in the lessons folder, which is never
pushed. Never put them in this repo or its pull requests.
