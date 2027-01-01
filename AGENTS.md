# AGENTS.md

## Agent skills

### Issue tracker

Issues and specs live in this repo's GitHub Issues, managed with the `gh` CLI. See `docs/agents/issue-tracker.md`.

### Triage labels

The repo uses the five default triage labels: `needs-triage`, `needs-info`, `ready-for-agent`, `ready-for-human` and `wontfix`. See `docs/agents/triage-labels.md`.

### Domain docs

The repo is single-context, with one `GLOSSARY.md` and `docs/adr/` at the root. See `docs/agents/domain.md`.

## WSL

Docker, kubectl and kind run only inside WSL, and Terraform runs there in its Docker image: call them from Git Bash as `MSYS_NO_PATHCONV=1 wsl bash -l /mnt/c/<script>`. Run git from Windows, since WSL's git can't read a worktree made on Windows.
