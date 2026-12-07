# Idlang

**A bidirectional English–Idoma language and cultural-learning platform preserving the language, history, and heritage of Benue State, Nigeria.**

Idlang combines text and speech translation with quizzes, a learning curriculum, community posts, profiles, messaging, and an e-library. The project uses a React frontend, a Go API and persistence layer, and a Python FastAPI service for neural machine translation, speech recognition, and text-to-speech.

Live site: <https://idlang.com.ng>

## Features

- English ↔ Idoma text translation
- Dictionary-first translation with a 1,225-entry committed dictionary
- Neural translation using NLLB-200
- English and Idoma speech-to-text
- Full audio pipeline: speech → text → translation → synthesized speech
- Interactive lessons and quizzes
- Learning tracks, daily practice, and curriculum management
- User accounts, profiles, connections, social feed, chat, and media uploads
- E-library with PDFs and other hosted resources
- SQLite for local development or Turso/libSQL for hosted deployments
- Guest translation trial with one-time access in the Go API

## Architecture

```text
Browser / React (Vite)
        |
        |  /api/*
        v
Go backend (:8080)
  - Authentication and sessions
  - Dictionary-first translation
  - Learning, social, library, and admin APIs
  - SQLite or Turso/libSQL persistence
  - Audio proxies
        |
        |  /translate, /transcribe, /pipeline
        v
Python FastAPI (:5005)
  - NLLB-200 neural translation
  - Whisper/Wav2Vec2 speech recognition
  - SpeechT5/VITS text-to-speech
```

A built frontend can also be served directly by the Python service as a single-container deployment.

## Technology stack

- **Frontend:** React 19, TypeScript, Vite 6, Tailwind CSS 4, Zustand
- **Backend:** Go 1.22, `net/http`, modernc SQLite, Turso/libSQL
- **ML service:** Python 3.11+, FastAPI, PyTorch, Transformers, Torchaudio
- **Audio:** Librosa, SoundFile, FFmpeg
- **Testing:** Node test runner, Playwright, Go tests, Pytest, Python unittest
- **Deployment:** Docker, Docker Compose, Vercel, Hugging Face, Render, or Fly.io

## Repository layout

```text
src/                         React application
  api/                       Frontend API clients
  components/                Translation, learning, feed, library, chat, and UI components
  store/                     Zustand state
  data/                      Local fallback lesson/data modules
backend/                     Go HTTP API and SQLite/libSQL persistence
  main.go                    Routes and server startup
  idoma_dictionary_v3.json   Primary 1,225-entry Idoma dictionary
  *_test.go                  Backend unit and integration tests
translator_service/          FastAPI ML and audio service
  backup_backend.py          API routes and optional static frontend serving
  services/                  NMT, ASR, TTS, and model loading
  tests/                     Translator service tests
data_pipeline/               Dictionary/corpus scraping and construction
training/                    NLLB fine-tuning notebook and checkpoint utilities
e2e/                         Playwright browser tests
tests/                       Frontend Node tests
docker-compose.yml           Full local three-service stack
Dockerfile.frontend          Combined React + FastAPI container
vercel.json                  Vercel SPA configuration
DEPLOYMENT.md                Detailed deployment and troubleshooting guide
```

## Translation behavior

The Go backend loads `backend/idoma_dictionary_v3.json` by default. `DICTIONARY_FIRST=true` makes an exact word or phrase lookup return immediately, avoiding model guesses for entries already in the dictionary.

When no exact dictionary match exists, the request is sent to the Python NMT service. The preferred Idoma checkpoint is `emoduh/nllb-eng-idoma`, a fine-tuned NLLB-200 model with an `idu_Latn` language token.

Stock NLLB-200 does not contain that token and may return an English copy or an error. See `.env.example` and [DEPLOYMENT.md](DEPLOYMENT.md) for the required model setup.

## Prerequisites

- Node.js 20 or newer
- npm
- Go 1.22 or newer
- Python 3.10 or newer
- Docker and Docker Compose for the full containerized stack
- Optional: NVIDIA GPU and the NVIDIA Container Toolkit

## Quick start with Docker Compose

```bash
cp .env.example .env
```

Set `NMT_MODEL_ID` in `.env` to an Idoma-capable checkpoint, for example:

```dotenv
NMT_MODEL_ID=emoduh/nllb-eng-idoma
```

Start the stack:

```bash
docker compose up --build
```

Open:

- Frontend: <http://localhost:7860>
- Go backend: <http://localhost:8080>
- Translator service: <http://localhost:5005>
- Backend health: <http://localhost:8080/health>
- Translator health: <http://localhost:5005/health>

Docker Compose downloads and caches model weights in a named volume and persists the backend database in `backend_data`.

## Run locally without Docker

### 1. Frontend

```bash
npm ci
npm run dev
```

The Vite development server runs at <http://localhost:5173> and proxies `/api` to the Go backend on port 8080.

### 2. Go backend

In a second terminal:

```bash
cd backend
go run .
```

It listens on `http://localhost:8080` by default. The Go module requires Go 1.22 or newer.

### 3. Python translator service

In a third terminal:

```bash
cd translator_service
python -m venv .venv
source .venv/bin/activate
python -m pip install -r requirements.txt

NMT_MODEL_ID=emoduh/nllb-eng-idoma \
uvicorn backup_backend:app --host 0.0.0.0 --port 5005
```

The model is loaded lazily on the first translation or audio request.

## Environment variables

Copy `.env.example` to `.env` for the complete list and comments.

### Translator service

| Variable | Default | Purpose |
|---|---|---|
| `NMT_MODEL_ID` | `facebook/nllb-200-distilled-600M` | Fine-tuned NLLB checkpoint; stock NLLB cannot generate Idoma correctly |
| `IDOMA_LANG_CODE` | `idu_Latn` | Idoma language token used by the checkpoint |
| `ALLOW_IGBO_FALLBACK` | `false` | Opt-in Igbo fallback for unsupported Idoma checkpoints; off by default |
| `HF_TOKEN` | unset | Hugging Face token for gated/private checkpoints |
| `DEVICE` | auto | `cpu` or `cuda` |
| `CACHE_DIR` | `./model_cache` | Downloaded-model cache |
| `CORS_ORIGINS` | `*` | Allowed origins for direct browser access |
| `PORT` | `5005` | Translator HTTP port |

### Go backend

| Variable | Default | Purpose |
|---|---|---|
| `PORT` | `8080` | Backend HTTP port |
| `TRANSLATOR_URL` | `http://localhost:5005` | Python translator base URL |
| `DICTIONARY_PATH` | `idoma_dictionary_v3.json` | Primary dictionary file |
| `DICTIONARY_FIRST` | `true` | Return exact dictionary matches before neural translation |
| `DATABASE_PATH` | `idlang.db` | Local SQLite database path |
| `LIBRARY_DIR` | `library` | E-library file directory |
| `ALLOWED_ORIGINS` | Local Vite origins | Exact browser origins allowed by the Go API |
| `CROSS_SITE_COOKIES` | `false` | Enables cross-site deployment cookie behavior |
| `INSECURE_COOKIES` | `false` | Allows non-Secure cookies for local HTTP |
| `TURSO_DATABASE_URL` | unset | Turso/libSQL database URL |
| `TURSO_AUTH_TOKEN` | unset | Turso authentication token |
| `RESEND_API_KEY` | unset | Resend API key for password-reset email |
| `PASSWORD_RESET_FROM` | unset | Verified sender address |

### Frontend

| Variable | Default | Purpose |
|---|---|---|
| `VITE_API_URL` | same origin | Go backend origin visible to browsers |

`VITE_API_URL` is compiled into the Vite bundle. Rebuild or redeploy after changing it. For split deployments, set it to the public Go backend URL—not directly to the Python Hugging Face Space—so dictionary routing remains active.

## API overview

### Public and account APIs

| Method | Route | Purpose |
|---|---|---|
| `GET` | `/health` | Backend and dictionary diagnostics |
| `GET` | `/ready` | Database and dictionary readiness |
| `POST` | `/api/translate` | English/Idoma text translation |
| `POST` | `/api/transcribe` | Audio transcription |
| `POST` | `/api/pipeline` | Speech → transcription → translation → audio |
| `POST` | `/api/auth/signup` | Create an account |
| `POST` | `/api/auth/login` | Sign in |
| `POST` | `/api/auth/logout` | Sign out |
| `GET` | `/api/auth/me` | Current user |
| `POST` | `/api/generate-lesson` | Generate lesson questions |

The Go backend also exposes profile, feed, messaging, connections, learning, admin, and e-library routes.

### Translator service routes

Each ML route is exposed at both `/route` and `/api/route`:

- `POST /translate` / `/api/translate`
- `POST /transcribe` / `/api/transcribe`
- `POST /pipeline` / `/api/pipeline`
- `POST /synthesize` / `/api/synthesize`
- `GET /health` / `/api/health`
- `GET /ready` / `/api/ready`

Example:

```bash
curl -X POST http://localhost:8080/api/translate \
  -H 'Content-Type: application/json' \
  -d '{"text":"water","source_lang":"English","target_lang":"Idoma"}'
```

## Tests

### Frontend unit tests

```bash
npm test
npm run lint
npm run build
```

### Playwright end-to-end tests

```bash
npx playwright install --with-deps chromium
npm run test:e2e
```

### Go tests

```bash
cd backend
go test ./...
go vet ./...
go build ./...
```

### Python and corpus tests

```bash
python -m pip install fastapi httpx python-multipart pytest
python -m pytest translator_service/tests
python -m unittest discover -s data_pipeline
python -m unittest discover -s training
```

GitHub Actions runs all of these checks for pull requests and pushes to `main`.

## Data and model pipeline

The corpus pipeline crawls public Idoma dictionary pages and builds cleaned train/dev/test splits.

```bash
python3 data_pipeline/scrape_idomaland.py --delay 8
python3 data_pipeline/build_corpus.py
python3 data_pipeline/build_dictionary.py
python3 data_pipeline/merge_dictionary.py
```

The `out/` and `cache/` directories are intentionally ignored and are not published. `backend/idoma_dictionary_v3.json` is the redistributable dictionary artifact derived from the curated entries and corpus data.

Please credit [IdomaLand](https://idomaland.org/dictionary) when redistributing or using this data.

## Deployment

See [DEPLOYMENT.md](DEPLOYMENT.md) for:

- Combined Hugging Face Docker or Gradio deployments
- Vercel frontend with a separate Go backend
- Render and Fly.io configuration
- Database migration and persistence
- Password-reset email setup
- Model verification and troubleshooting

A single-container image can be built with:

```bash
docker build -f Dockerfile.frontend -t idlang .
docker run -p 7860:7860 \
  -e NMT_MODEL_ID=emoduh/nllb-eng-idoma \
  idlang
```

## Contributing

1. Fork the repository and create a feature branch.
2. Install and run the relevant frontend, Go, Python, or pipeline tests.
3. Keep dictionary claims and model changes documented and verifiable.
4. Do not commit credentials, model caches, scraped outputs, databases, uploads, or local environment files.
5. Open a pull request against `main`.

## License

No license file is currently published in this repository. If you plan to reuse, modify, or distribute the project, contact the repository owner to clarify licensing terms.

## Acknowledgments

- Idoma language and cultural content sourced with attribution to [IdomaLand](https://idomaland.org/dictionary)
- NLLB-200 by Meta AI
- Hugging Face Transformers and the open-model ecosystem
- The Idoma communities of Benue State working to preserve their language and oral history
