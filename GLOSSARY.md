# gym-tracker-watcher

Watches the live gym-tracker site and records whether it is up and how fast it
loads.

## Language

**Watcher**:
The service in this repo.
_Avoid_: Monitor, prober, bot

**Watched site**:
The live gym-tracker site that the watcher looks at and never changes.
_Avoid_: Target, app

**Check**:
One visit to the watched site, covering its page and its main script.
_Avoid_: Probe (that word is kept for Kubernetes health probes), ping, test

**Result**:
What one check found: whether the site was up, and how long the page took.
_Avoid_: Status, record

**Stage**:
A part of the project that is finished and usable by itself.
_Avoid_: Phase, milestone

**Gate**:
What Josh must pass before a stage 1 pull request merges or deploys: a perfect
lesson score and one hands-on task.
_Avoid_: Quiz, approval
