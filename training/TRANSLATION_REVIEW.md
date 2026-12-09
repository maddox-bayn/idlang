# Corrections and the next training snapshot

The result menu in Translate or Messages lets a signed-in user submit the source,
original output, and proposed translation. The user explicitly shares those texts
for admin review and training. Normal translations and DMs are not collected.
An administrator opens /admin#corrections, checks direction, meaning, dialect and
permission to train, and approves or rejects. Approval immediately adds the pair
to the backend approved_training_pairs view. Competing decisions use a conditional
update; duplicates export once. Decisions do not change the running model.

Download the admin-only JSONL export and keep it private. From the repository root:

    python training/merge_reviewed_pairs.py --approved approved-idoma-pairs.jsonl --output train-next.jsonl

This produces the same eng_Latn/idu_Latn schema used by the existing prepared
splits. It retains the base training rows and excludes new pairs matching either
side of a held-out example or the smoke seed. Review near duplicates and rights
before accepting a snapshot. This command never trains or publishes a model.

## Inansco's Otukpo contribution

From inansco/otukpo-train-stage2, commit ebf410c, the migration stages the two
rows marked user-confirmed and one marked user-corrected conflict. The other
564 rows include scraped entries, mixed dialects and material explicitly flagged
for verification. The contributor's train/dev/test splits and Colab training
script remain on that branch. Keep the original credit and dialect notes during
review. The staged entries require the same approval as a learner suggestion.

## Baseline

training/baselines/2026-12-09-smoke.jsonl records eight unique directional
requests from the five smoke rows in data_pipeline/eval_seed.tsv. A local Go API
used the production dictionary and configured public Python upstream. Render's
public health reported 1,225 dictionary entries and dictionary-first routing.
The upstream /health answered, /ready returned 404, and inference identified
itself only as NLLB-200. The deployed revision was unavailable.

One of three English inputs and one of five Idoma inputs matched a reference
exactly after NFC and case folding. Accent differences count here. These shared-
source smoke examples do not measure conversational accuracy. Preserve the rows,
obtain independent native-reviewed conversational references and rerun before
comparing models. No independent 100-pair conversational set was found in main.
Use an authorized local session in IDLANG_BENCHMARK_COOKIE:

    python training/evaluate_service.py --url http://localhost:8080 --pairs data_pipeline/eval_seed.tsv

## Speech deployment

Deploy translator_service to the configured model host as well as the Go and
React updates. GET /api/language-capabilities on Go reflects the model service's
/language-capabilities. Missing capabilities leave typed translation available.
Each speech stage starts disabled. On Python startup, approved stages run an
inference probe independently. Refresh the availability in the UI after warm-up.

For each ASR_ENGLISH, ASR_IDOMA, TTS_ENGLISH or TTS_IDOMA prefix, configure
PREFIX_MODEL, PREFIX_REVISION (full checkpoint commit), PREFIX_APPROVED (exact
model@revision after native review), and PREFIX_PROBE_TEXT. For ASR also mount
PREFIX_PROBE_WAV, a consented short recording matching the expected transcript.
Test synthesis with native listeners before marking the revision approved. The
startup check verifies generation of readable nonempty WAV audio. It cannot
judge pronunciation. Provide any necessary model access tokens on the inference
host. The default generic Idoma recognizer and English substitute are ineligible.

For English SpeechT5 playback, mount a licensed 512-element NumPy speaker embedding
and set TTS_ENGLISH_SPEAKER_EMBEDDING to its path.

For optional Nigerian Pidgin output set NMT_PIDGIN_MODEL to a verified dedicated
English-to-Pidgin seq2seq checkpoint or one supporting eng_Latn and pcm_Latn.
Set NMT_PIDGIN_REVISION, NMT_PIDGIN_APPROVED, NMT_PIDGIN_PROBE_TEXT and
NMT_PIDGIN_EXPECTED. Configure TTS_PIDGIN_MODEL (VITS), TTS_PIDGIN_REVISION,
TTS_PIDGIN_APPROVED and TTS_PIDGIN_PROBE_TEXT for audio. Verify usage rights
and native quality before enabling either stage. The UI uses the English side
of the displayed result; this includes a pivot for Idoma inputs.

Set NMT_MODEL_ID and optional NMT_REVISION to pin the main English/Idoma model.
Use the model identifier and revision returned by inference to compare releases.
