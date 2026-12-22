# T12 decisions (lead)

- The image is published only from a version tag: started by hand on a branch, the workflow stops with a failure, so that "latest" is never an unfinished version.
- The release skill says to start it on the newest tag, since an older one would move "latest" back.
- T12 is merged after T11, which brings the button words the guide names.
- One container is upgraded by making the new one beside the old one, sharing its storage and settings (`--volumes-from`, `--env-file`); nothing is removed before the person has seen their messages in the new one. The first draft removed the old one first: with `--rm` and no named volume that deletes the data (review, tried).
- The copy outside Docker is a step, not an option.
- A pre-release tag does not move "latest".
- The old container is renamed first, and the new one gets its name, so that a proxy and scheduled commands find it.
