# The sketch

Every screen of the new look, as pages you can open. It is today's app with [`formward.css`](../formward.css) over it, and a drawn page for each screen that doesn't exist yet. **It is not product code:** nothing in it is tested, the drawn pages do nothing, and the build starts from the tests and the design, not from here.

```bash
planning/design/sketch/run.sh        # start it, needs Go and Python 3
planning/design/sketch/run.sh stop
```

Then sign in with `admin` / `admin` and open <http://127.0.0.1:18093/admin/s/all>, a list of every screen and state. The hosted ones are on port 18094. Set your device to dark to see them dark.

| File | What it is |
|---|---|
| `app.patch` | the changes to the templates, `static/app.js` and a few handlers, on the commit named in `run.sh` |
| `gen/` | the drawn pages: `b2.py` to `b6.py`, one per batch, `b7.py`, the small states of phase 2, `b8.py`, extras and the payment itself, `b9.py`, a step an agent prepared and a step only for a tag, and `b10.py`, running the service and changed terms; `kit.py` has the parts they share, `mail.py` the emails |
| `pictures/` | pictures of the app used on the drawn website |
| `seed.py` | the example forms and messages |

People, companies, prices and limits in it are made up.
