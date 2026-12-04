# Deploying Idlang

## Read this first

**One environment variable decides whether this app works: `NMT_MODEL_ID`.**

Stock NLLB-200 has no Idoma. Its tokenizer holds 202 language codes and `idu_Latn`
is not one of them, so it resolves to `<unk>` and the decoder, given no
target-language signal, copies the input. That is the "English in, English out"
bug — not a serving bug, a missing-language bug:

```
eng_Latn -> 256047  ok
ibo_Latn -> 256073  ok
idu_Latn -> 3       <unk>   <-- Idoma
```

So before deploying:

1. Train a checkpoint with `training/train_idoma_nllb.ipynb` (Colab, free T4). It
   adds `idu_Latn`, resizes the embeddings, seeds the new row from `ibo_Latn`, and
   pushes to **your own public, ungated** repo.
2. Set `NMT_MODEL_ID=<your-username>/nllb-eng-idoma` everywhere the Python service
   runs.

If you skip this, the service now returns a clear configuration error for Idoma
instead of silently handing back English. That is deliberate.

**Do not deploy a gated model.** The original failure chain was exactly this:
`mrheartng/idu-eng-translator` is `gated: manual`, its `resolve/` endpoints return
401, so the code fell through to stock NLLB. Verify yours is reachable without a
token:

```bash
curl -sI https://huggingface.co/<user>/nllb-eng-idoma/resolve/main/config.json | head -1
# expect: HTTP/2 200      (401 means gated — the deploy will silently degrade)
```

---

## Topologies

| | Frontend | API | When to use |
|---|---|---|---|
| **A. Single container** | served by FastAPI | same origin | Simplest. One Hugging Face Docker Space, no CORS, no second host. |
| **B. Split** | Vercel | separate backend host | What you asked for. Frontend on Vercel's CDN, model on a box with real RAM. |

Both are supported by the code: every Python endpoint is registered twice, bare
(`/translate`, for the Go backend) and under `/api` (`/api/translate`, for
browsers). The frontend always calls `/api/*`.

---

## Path A — single container (simplest)

Builds the React assets and serves them from the same FastAPI process that answers
`/api/*`. No CORS configuration, nothing to keep in sync.

```bash
docker build -f Dockerfile.frontend -t idlang .
docker run -p 7860:7860 -e NMT_MODEL_ID=<user>/nllb-eng-idoma idlang
# open http://localhost:7860
```

`VITE_API_URL` defaults to empty in this image, which means same-origin. Do not set
it here.

### As a Hugging Face Docker Space

1. Create a Space → SDK **Docker**.
2. Push this repo to it.
3. Rename `Dockerfile.frontend` to `Dockerfile` (Spaces looks for that name), or
   add one line: `FROM idlang` is not enough — copy the file instead.
4. Space **Settings → Variables**: `NMT_MODEL_ID=<user>/nllb-eng-idoma`.
5. Space **Settings → Secrets**: `HF_TOKEN` — only if your model is private.

Spaces requires port 7860, which the image already exposes.

> The existing Space in `translator_service/README.md` is a **Gradio** Space
> (`sdk: gradio`) running `app.py`. That serves the Gradio UI, not the React app,
> and does not expose `/api/*`. It is fine on its own, but a Vercel frontend
> cannot call it — use a Docker Space for Path B.

---

## Path B — Vercel frontend + hosted backend

### B1. Deploy the Python translator service

It needs ~2.5GB of RAM for the 600M model, so free tiers with 512MB will OOM. The
Hugging Face free CPU tier (16GB) is comfortable; Fly and Render need resizing.

**Hugging Face Gradio Space** (free — start here):

Docker Spaces now require billing on the account, and `cpu-basic` requires PRO, so the
free route is a **Gradio Space on ZeroGPU**. That is not a limitation: Gradio is a
FastAPI app underneath, and `space_app.py` mounts the Gradio UI beneath the FastAPI app
from `backup_backend.py`, so one free Space serves the UI *and* `/api/*`.

1. Create a Space → SDK **Gradio** → hardware **ZeroGPU**. It is free for a personal
   account in good standing (verified email, older than 30 days), up to 2 such Spaces.
   Requesting ZeroGPU on a *Docker* Space instead fails with
   `CONFIG_ERROR: ZeroGPU is only available on Gradio SDK`.
2. Push the *contents of* `translator_service/` to the Space root.
3. Use `README.space-gradio.md` as the Space's `README.md`. It sets
   `app_file: space_app.py`, which is what makes Spaces run the composed
   FastAPI+Gradio entry point instead of the UI alone.
4. Space **Settings → Variables**:

```
NMT_MODEL_ID=emoduh/nllb-eng-idoma
CORS_ORIGINS=https://<your-project>.vercel.app
```

`PORT` is unnecessary — Spaces routes to 7860 and `space_app.py` defaults to it.

**The models run on CPU on this tier, by design.** ZeroGPU lends a GPU only for the
duration of an `@spaces.GPU` call, driven by Gradio's event loop — a FastAPI route can
never hold that allocation — and a free account gets 5 minutes of GPU time per day,
which a few dozen sentences would spend. So `space_app.py` sets `DEVICE=cpu` for the
whole process before anything reads it: no variable to set, no quota consumed, both
interfaces working, a few seconds per sentence.

Route precedence is registration order in Starlette: `backup_backend` registers its
routers at import, before the mount at `/`, so `/api/*` and the bare paths always
win and only unmatched paths reach the Gradio UI.

**Hugging Face Docker Space** (needs billing; use if you have it):

1. Create a Space → SDK **Docker** → CPU basic.
2. Push the *contents of* `translator_service/` to the Space root, so its
   `Dockerfile` lands at the top level where Spaces looks for it.
3. Use `README.space-docker.md` as the Space's `README.md`. The `README.md` already
   in that directory declares `sdk: gradio` — Spaces reads `sdk:` from `README.md`
   alone, so pushing that one makes Spaces ignore the `Dockerfile` and try to launch
   Gradio. The Docker card also sets `app_port: 7860`.
4. Space **Settings → Variables**:

```
NMT_MODEL_ID=emoduh/nllb-eng-idoma
CORS_ORIGINS=https://<your-project>.vercel.app
PORT=7860
```

`CORS_ORIGINS` matters: it defaults to `*`, and a wildcard origin cannot be
combined with credentialed requests, so name your real origin in production.

`DICTIONARY_FIRST` has no effect here — only the Go backend reads the dictionary.
This service always answers from the model.

No secret is required — `emoduh/nllb-eng-idoma` is public and ungated. Add `HF_TOKEN`
as a Secret only for a gated or private checkpoint.

The model loads lazily, on the first translation rather than at boot, so `/health`
turns green minutes before `/api/translate` will answer. Without the
persistent-storage add-on the 2.46GB download repeats after every restart; with it,
add `CACHE_DIR=/data/model_cache`.

To check the image locally first:

```bash
docker build -f translator_service/Dockerfile -t idlang-translator translator_service
docker run -p 7860:7860 -e PORT=7860 \
  -e NMT_MODEL_ID=emoduh/nllb-eng-idoma idlang-translator
```

**Fly.io:**

```bash
fly launch --dockerfile translator_service/Dockerfile --no-deploy
fly scale memory 4096
fly secrets set NMT_MODEL_ID=emoduh/nllb-eng-idoma
fly secrets set CORS_ORIGINS=https://<your-project>.vercel.app
fly deploy
```

**Render:** New → Web Service → Docker, `translator_service/Dockerfile`, instance
with ≥2GB RAM, same environment variables. Render assigns the port through `PORT`,
which the image now honours.

Verify before moving on:

```bash
curl https://<backend-host>/health
curl -s https://<backend-host>/api/translate \
  -H 'Content-Type: application/json' \
  -d '{"text":"water","source_lang":"English","target_lang":"Idoma"}'
```

The response must not contain `"water"`. If it does, `NMT_MODEL_ID` is wrong or
the checkpoint has no `idu_Latn` token.

### B2. Optional: the Go backend

The Go service adds exact dictionary lookup ahead of the model, plus
`/api/generate-lesson`. It is optional — the frontend works against the Python
service directly. If you deploy it, point the browser at Go and Go at Python:

```bash
docker build -f backend/Dockerfile -t idlang-backend .   # context is the repo root
docker run -p 8080:8080 -e TRANSLATOR_URL=https://<backend-host> idlang-backend
```

The dictionary the backend serves, `backend/idoma_dictionary_v3.json`, is committed
and copied into the image by the Dockerfile, so a build from git gets working
dictionary-first routing with no extra step. Confirm it after deploying:

```bash
curl -s $URL/health
# {"status":"healthy","dictionary_source":"idoma_dictionary_v3.json",
#  "dictionary_entries":1225,"dictionary_skipped":0,...}
```

`"status":"degraded"` means the primary dictionary did not load and lookups are
falling through to the model. That is the failure this check exists to catch: the
earlier setup kept the dictionary out of git and expected it as a Render Secret
File, the secret was never added, and the deploy served the fabricated
`idoma_dictionary_v2.json` while still reporting itself healthy. v2 has since been
deleted, so there is nothing wrong left to fall back to.

Leave `DICTIONARY_FIRST=true`: the fine-tune is dictionary-level and guesses at
words it has not seen, so lookups are best at exactly what the model is worst at.
Set it to `false` only to evaluate the checkpoint on words the dictionary covers.

### B3. Deploy the frontend to Vercel

`vercel.json` is already in the repo (Vite preset, `dist` output, SPA rewrite that
excludes `/api/*`, immutable caching for hashed assets).

```bash
npm i -g vercel
vercel            # preview
vercel --prod     # production
```

Or import the repo at <https://vercel.com/new> — the framework is detected.

Set **one** environment variable in Vercel → Settings → Environment Variables:

```
VITE_API_URL = https://<backend-host>
```

It is a build-time variable — Vite inlines `VITE_*` into the bundle — so
**redeploy after changing it**. Changing it in the dashboard alone does nothing to
an already-built deployment.

Values it accepts:

| Value | Meaning |
|---|---|
| `https://api.example.com` | send `/api/*` there |
| *(empty string)* | same origin — for Path A |
| *(unset)* | same origin in a production build, `http://localhost:8080` in `vite dev` |

> **Point it at the Go backend, not the Hugging Face Space.** The Space serves
> `/api/translate` as well, so setting `VITE_API_URL` to
> `https://<user>-<space>.hf.space` *works* — requests succeed and translations come
> back. What it silently skips is the Go backend, and with it the whole
> dictionary-first chain, so every word is answered by the model even when the
> dictionary has a correct entry for it. The symptom is that the app "ignores the
> dictionary" while the backend, tested directly with `curl`, is demonstrably
> routing correctly.
>
> Right value for a split deploy:
>
> ```
> VITE_API_URL = https://idlang-backend.onrender.com
> ```
>
> Check what a built deployment is actually calling by opening the browser devtools
> Network tab and translating a word — the request host is the one that matters, and
> a dictionary hit comes back with an `explanation` beginning
> `Found in dictionary [...]`.

---

## Local development

```bash
# terminal 1 — Python translator
cd translator_service
pip install -r requirements.txt
NMT_MODEL_ID=<user>/nllb-eng-idoma uvicorn backup_backend:app --host 0.0.0.0 --port 5005

# terminal 2 — Go backend (optional)
cd backend && go run .

# terminal 3 — frontend
npm install && npm run dev     # http://localhost:5173, proxies /api to :8080
```

Or the whole stack:

```bash
cp .env.example .env     # then set NMT_MODEL_ID
docker compose up --build
# frontend  http://localhost:7860
# backend   http://localhost:8080
# translator http://localhost:5005
```

Compose runs on CPU by default. For a GPU, set `DEVICE=cuda` and uncomment the
`deploy:` block under `translator` — it needs the NVIDIA container toolkit, and
leaving it enabled on a CPU-only host makes `up` fail outright.

---

## Environment variables

### Python translator service

| Variable | Default | Notes |
|---|---|---|
| `NMT_MODEL_ID` | `facebook/nllb-200-distilled-600M` | **Set this** to `emoduh/nllb-eng-idoma`. The stock default cannot produce Idoma. |
| `IDOMA_LANG_CODE` | `idu_Latn` | Change only if your checkpoint uses another code. |
| `ALLOW_IGBO_FALLBACK` | `false` | Emit Igbo with a warning instead of erroring. Igbo is not Idoma. |
| `HF_TOKEN` | — | Gated/private repos only. Never commit it. |
| `CORS_ORIGINS` | `*` | Comma-separated browser origins. Set it in production. |
| `DEVICE` | autodetect (`cpu` under `space_app.py`) | `cuda` or `cpu`. Do not force `cuda` without a GPU — and note ZeroGPU has one only inside a Gradio event, so the Space entry point pins `cpu`. |
| `CACHE_DIR` | `./model_cache` | Mount a volume here to avoid re-downloading ~2.5GB. |
| `PORT` | `5005` | Hugging Face Spaces requires `7860`. |
| `FRONTEND_DIR` | `./dist` beside the module | Static build to serve, if present. |

### Go backend

| Variable | Default | Notes |
|---|---|---|
| `TRANSLATOR_URL` | `http://localhost:5005` | Where the Python service lives. |
| `PORT` | `8080` | |
| `DICTIONARY_PATH` | `idoma_dictionary_v3.json` | 1,225 entries, committed. |
| `DICTIONARY_FIRST` | `true` | `false` sends every request to the model. |

### Frontend (build time)

| Variable | Default | Notes |
|---|---|---|
| `VITE_API_URL` | same origin in prod | Must be reachable from the **browser**, not from inside Docker. |

---

## Verifying a deployment

```bash
# 1. the service is up
curl https://<backend-host>/health

# 2. it actually translates — this is the test that matters
curl -s https://<backend-host>/api/translate \
  -H 'Content-Type: application/json' \
  -d '{"text":"water","source_lang":"English","target_lang":"Idoma"}'
```

Expect Idoma (`Ennkpo` central, `Enyi` western). Three failure signatures:

| Response | Cause |
|---|---|
| `"translation": "water"` | Echoing the input. `NMT_MODEL_ID` points at a checkpoint with no `idu_Latn`. |
| HTTP 500, *"has no 'idu_Latn' token"* | The guard working as intended. Set `NMT_MODEL_ID`. |
| `"warning": "...Igbo..."` | `ALLOW_IGBO_FALLBACK=true` is on and you are getting Igbo. |

Then in the browser: open the Vercel URL, translate a word, and check the Network
tab shows requests going to your backend and not to `localhost:8080` (that means
`VITE_API_URL` was missing at build time — redeploy).

---

## Troubleshooting

**Everything returns English.** The one bug this whole change set exists to fix.
Check `NMT_MODEL_ID`, then verify the checkpoint directly:

```python
from transformers import AutoTokenizer
tok = AutoTokenizer.from_pretrained("<user>/nllb-eng-idoma")
print(tok.convert_tokens_to_ids("idu_Latn"), tok.unk_token_id)  # must differ
```

**CORS errors in the browser console.** Set `CORS_ORIGINS` to your exact Vercel
origin, scheme included, no trailing slash.

**Vercel build fails on TypeScript.** `npm run build` runs `tsc -b` first. Run it
locally to see the same errors.

**404 on `/api/translate` in the single container.** You are running an old image;
the `/api` aliases were added in `backup_backend.py`. Rebuild.

**Space restarts / OOM.** The 600M model needs ~2.5GB. Use a larger instance, or
`facebook/nllb-200-distilled-600M` is already the small one — there is no lighter
option that supports the added token.

**Model re-downloads on every restart.** Mount a volume at `CACHE_DIR`.

**Audio routes fail with "python-multipart required".** `pip install -r
translator_service/requirements.txt` — it is listed there; an older image may
predate it.

**Space dies with "No @spaces.GPU function detected during startup".** The message names
the wrong cause, and the log looks healthy right up to `Uvicorn running on
http://0.0.0.0:7860` followed by `Shutting down`. `spaces` POSTs its readiness report from
inside `gr.Blocks.launch`, which it monkey-patches at import
(`gradio.one_launch(startup)`). `space_app.py` never calls `launch()` — it serves the
composed FastAPI+Gradio app with uvicorn — so the report must be sent by hand, which
`_zerogpu_startup_report()` does immediately before binding. If you replace that entry
point with something that also bypasses `launch()`, carry that call across. Note the probe
function alone is not enough: `startup()` early-returns when no `@spaces.GPU` function is
registered, so you need both the probe *and* the report.

**UI loads but the translate buttons do nothing; `/_app/immutable/*` all 404.** The
container log shows `Invalid port: '7861_appimmutableassets0.D0c57pBM.css'` — the request
path with every slash removed, appended to a port. Hugging Face sets `GRADIO_SSR_MODE=true`
(Gradio's own default is `False`), which starts a Node SSR server and installs a middleware
proxying non-internal paths to it. That proxy does
`full_path.replace(mounted_path, "")`, and with the app mounted at `path="/"` this strips
*all* slashes, producing `http://0.0.0.0:7861_appimmutable...`. httpx rejects the port and
the handler's bare `print(e)` swallows the traceback. `space_app.py` therefore passes
`ssr_mode=False`, which skips that middleware entirely and serves Gradio's client-rendered
bundle. Keep it off, or mount at a real subpath instead of `/`.

Related: **do not trust `PORT` on a Space.** Gradio's `start_node_server` does
`env = os.environ; env["PORT"] = str(port)` — an alias, not a copy — so starting the SSR
Node server rewrites `PORT` to `7861` inside the Python process. Hugging Face routes
external traffic to 7860 regardless, so `_choose_port()` prefers 7860 whenever `SPACE_ID`
is set and only falls back to `PORT`. On Render and Fly, where the assigned `PORT` really
is the routed one, that precedence flips.

**The Gradio UI renders perfectly but every button fails with `Error: No API found`.**
Assets are all 200, the page looks right, and the only console error is that one line. It
comes from `submit.ts` (`if (!api_info) throw new Error("No API found")`), and the real
fault is upstream in the *shape* of what `get_api_info` returns.

`GET /` inlines the schema into the page — `window.gradio_api_info = {{ gradio_api_info }}`
in `templates/frontend/index.html`, filled by `routes.py:584` — so the client never fetches
`/gradio_api/info` and there is nothing in the container log to see. It then does:

```js
if (api_info.named_endpoints["/predict"] && !api_info.unnamed_endpoints["0"])
...
} catch (e) {
    "Could not get API info. " + e.message;   // an expression statement — discarded
}
```

`app.py` used to override `gr.Blocks.get_api_info` to return `{}` outright, to sidestep the
schema scanner. With no `named_endpoints` key, `undefined["/predict"]` throws `TypeError`,
the catch block builds a string and drops it on the floor, `view_api` returns `undefined`,
and `submit` reports `No API found`. One missing key, two silently swallowed errors.

The override now calls the real scanner and only falls back on failure — and the fallback is
`{"named_endpoints": {}, "unnamed_endpoints": {}}`, the shape Gradio's own implementation
starts from. An empty-but-shaped schema is safe for the UI: it submits by `fn_index`, and
both consumers of a missing `endpoint_info` already guard for it
(`endpoint_info?.parameters[index]?.component` in `walk_and_store_blobs`, and an explicit
undefined branch in `map_data_to_params`). Only the API-docs panel goes quiet.

**If you ever stub a Gradio internal, return its real shape, not `{}`.**

**Harmless 404s in the Space log.** Two show up on every boot and neither is a fault:
`/manifest.json` (served only when `blocks.pwa` is set — `routes.py:1498`) and
`/static/fonts/{ui-sans-serif,system-ui}/*.woff2`. Those two are CSS *generic families*
listed in the Soft theme's font stack (`themes/soft.py:21-22`) that Gradio requests as if
they were font files; the browser falls back to the real system font. Ignore both.

**`❌ Translation Error: 'list' object has no attribute 'keys'`.** The UI works, the model
downloads, and the failure only appears when you press Translate — because the checkpoint is
fetched on the first translation, not at boot. The fault is in the *published checkpoint*,
not in this repo: `emoduh/nllb-eng-idoma`'s `tokenizer_config.json` declares

```json
"extra_special_tokens": ["idu_Latn"]
```

a JSON array, where transformers 4.x requires an object. `_set_model_specific_special_tokens`
is annotated `list[str]` but its body calls `.keys()`; the body wins.

It is a **transformers 4/5 disagreement about one key**. v5 renames the training code's
`additional_special_tokens` to `extra_special_tokens`, keeps it as a list, and
`save_pretrained` writes that list out; v4 reads the same key name as a mapping. Training ran
on v5 (the notebook's `>=4.40` was unpinned), the service pins `<5`, so the checkpoint could
not load. Confirmed against the live `tokenizer.json` on both majors:

| config value | transformers 4.57.6 | transformers 5.16.1 |
|---|---|---|
| `["idu_Latn"]` | ❌ `'list' object has no attribute 'keys'` | ✅ loads |
| `{"idu_Latn": "idu_Latn"}` | ✅ loads | ✅ loads |

Two things were changed. `translator_service/tokenizer_compat.py` repairs the value at load
time, so **the deployment needs nothing from the Hub to work** — it retries only after this
exact `AttributeError`, so a correct checkpoint takes the library's normal path untouched and
any other error (a gated 401, a missing repo) still fails loudly. And the notebook now
installs `"transformers>=4.40,<5"` and asserts the major, so the next training run cannot
reproduce it.

The checkpoint itself is still worth fixing for anyone doing a plain
`AutoTokenizer.from_pretrained("emoduh/nllb-eng-idoma")` — a corrected file and upload
instructions are in `training/checkpoint_fix/`.

**Translation returns fluent text, but it is Igbo, not Idoma.** Symptoms: `water` →
`mmiri`, `Enyi` → `friend`, `Ennkpo` → `cockroach`. All three are Igbo. This means the
checkpoint was **never fine-tuned** — and it is the hardest failure in this project to spot,
because every other check passes.

The training notebook creates `idu_Latn` by *copying* the `ibo_Latn` embedding row (cell 15),
so that training has a usable prior instead of a random vector. Training is what then moves
that row apart. If training never runs, you get a checkpoint that loads cleanly, resolves
`idu_Latn` to a real id, is not `<unk>`, does not echo its input, and generates fluent
sentences — in Igbo, because the row `forced_bos_token_id` points at *is* Igbo's row.

Confirmed on the first published `emoduh/nllb-eng-idoma` by range-requesting individual
tensors out of both safetensors files (no full download needed):

```
row                      base L2      ft L2           cos      max|d|
ibo_Latn                8.103491   8.103491    1.00000000   0.000e+00
eng_Latn                5.297757   5.297757    1.00000000   0.000e+00
idu(ft) vs ibo(base)    8.103491   8.103491    1.00000000   0.000e+00

model.encoder.layers.0.self_attn.q_proj.weight   max|delta|=0.000e+00  IDENTICAL
model.decoder.layers.11.fc2.weight               max|delta|=0.000e+00  IDENTICAL
```

Every sampled tensor was bit-identical to `facebook/nllb-200-distilled-600M`. What had been
uploaded was stock NLLB with one structural edit: the embedding matrix resized and
`idu_Latn` seeded from Igbo. `trainer.train()` never reached the upload — most likely a
Colab session that dropped during the 12-epoch run while the upload cell ran later against
the pre-training `OUTPUT_DIR`.

Two guards were added so this cannot ship again:

- **Notebook GUARD 3** (before save/upload) reloads the base model, asserts that most
  tensors differ from it, and asserts `idu_Latn` is no longer byte-identical to its
  `ibo_Latn` seed. Note that the pre-existing GUARD 2 — the echo check — *passes* an
  untrained checkpoint, since `water` → `mmiri` is not an echo. Only a base-weight
  comparison catches it.
- **`app.py:_check_idoma_row_trained`** repeats the embedding-row half at load time and
  surfaces a warning on every translation. It warns rather than raises: degraded output the
  user is told about beats a dead service. A trained checkpoint prints
  `✅ 'idu_Latn' embedding has diverged from its 'ibo_Latn' seed` at startup instead.

If you see this, re-run the notebook and let it finish; nothing in the service can fix it.

**Idoma audio sounds like English.** It is English. Idoma synthesis requires a
VITS/MMS-TTS checkpoint (the code reads `.waveform`, which only VITS returns). One
exists — `mrheartng/idoma-mms-tts-eng` — but it is `gated: manual`, so an
unattended deploy cannot download it, and defaulting to it would repeat the
original failure: a gated model that 401s and falls through. The default
`TTS_IDOMA_MODEL` is therefore SpeechT5, so the service loads the English voice
instead and sets an `X-Voice-Warning` header on `/synthesize`. Once you have been
granted access, set `TTS_IDOMA_MODEL=mrheartng/idoma-mms-tts-eng` and supply
`HF_TOKEN`. English TTS keeps working either way — the two models are loaded
independently, so a bad `TTS_IDOMA_MODEL` no longer takes all synthesis down.

---

## What not to publish

The scraped corpus in `data_pipeline/out/` stays local — the raw JSONL with each
page's `url` and `definition`, and the train/dev/test splits. `.gitignore` and
`.dockerignore` both exclude it.

What *does* ship is `backend/idoma_dictionary_v3.json`, and since the corpus was
merged into it that includes ~1,000 English/Idoma pairs derived from idomaland.org —
the English/Idoma/dialect triples the lookup needs, and nothing else from the source
pages. That is a deliberate call: keeping the dictionary out of git is what caused
Render to serve the fabricated v2 for the whole of the first deploy. Credit
idomaland.org in the README and on the model card. `.gitignore` carries the full
reasoning and the Secret File alternative if you would rather not redistribute it.

Also: `.clauderc` contains a bearer token. It is gitignored, but it has existed on
disk in plaintext — rotate it.

## Preserve accounts, posts and uploads across Render deploys

Before deploying the Go service, confirm it points to the existing production database. For Turso, set both `TURSO_DATABASE_URL` and `TURSO_AUTH_TOKEN` on the backend. For local SQLite on Render, mount a persistent disk and set `DATABASE_PATH` to a file on that mount. The service refuses to start on Render with neither option. An explicit path on an ephemeral filesystem still loses data.

If the current service uses local SQLite, back up its live database and its `uploads` directory before replacing the instance. Move the data to the persistent store and verify post counts there before switching traffic. New profile photos and uploaded feed attachments live in the database. Legacy disk-only URLs still require the original files. For a missing attachment on an existing post, its author can use the feed’s restore action with the original file.

### Application and model readiness

Set both Turso values when applying the Render blueprint. The Go service exposes
`/ready` for the database and primary dictionary. A 503 keeps an incomplete
instance out of rotation. Its existing `/health` endpoint gives dictionary
diagnostics. Model outages leave dictionary lookup, learning, and library routes
available. On the Python host, `/health` checks the process and `/ready` loads
and checks the translation checkpoint. The latter can incur a cold start and
does not evaluate linguistic quality or the speech models.

Local Compose retains SQLite in the named `backend_data` volume across container
replacement. An existing installation using a container-local database needs a
consistent SQLite backup copied into that volume before replacing its backend.

### Password reset email

On the Go backend set `RESEND_API_KEY` to an email-sending API key and
`PASSWORD_RESET_FROM` to a sender on your verified Resend domain. Restart the
backend after updating its environment. Links open the production Idlang site
and expire after 30 minutes. With no sender configured, the request endpoint
returns a service-unavailable response. Verify delivery with a team-owned
account after configuring the sender.
