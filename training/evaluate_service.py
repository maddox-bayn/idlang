"""Measure a running Go translation API against human references, in both directions."""
import argparse
import collections
import json
import os
import time
import unicodedata
import urllib.error
import urllib.request
from pathlib import Path


def measure(url, pairs):
    groups = collections.defaultdict(set)
    for line in pairs.read_text(encoding="utf-8").splitlines():
        if not line.strip() or line.startswith("#"):
            continue
        en, idu, *_ = line.split("\t")
        groups[("English", "Idoma", en)].add(idu)
        groups[("Idoma", "English", idu)].add(en)
    cookie = os.environ.get("IDLANG_BENCHMARK_COOKIE")
    headers = {"Content-Type": "application/json"}
    if cookie:
        headers["Cookie"] = cookie
    for (source, target, text), references in groups.items():
        req = urllib.request.Request(url.rstrip("/") + "/api/translate",
              json.dumps({"text": text, "source_lang": source, "target_lang": target}).encode(), headers)
        row = {"source_lang": source, "input": text, "references": sorted(references)}
        start = time.monotonic()
        try:
            with urllib.request.urlopen(req, timeout=100) as response:
                data = json.load(response)
            row.update(output=data["translation"], route=data.get("source"), model=data.get("model"))
            normalize = lambda s: unicodedata.normalize("NFC", s.strip()).casefold()
            row["exact_match"] = normalize(data["translation"]) in {normalize(ref) for ref in references}
        except urllib.error.HTTPError as exc:
            if exc.code in (401, 403):
                raise SystemExit("Benchmark needs an authorized session cookie.") from exc
            row["error"] = exc.code
        except (TimeoutError, urllib.error.URLError) as exc:
            row["error"] = type(exc).__name__
        row["latency_ms"] = round((time.monotonic() - start) * 1000)
        print(json.dumps(row, ensure_ascii=False), flush=True)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--url", required=True)
    parser.add_argument("--pairs", type=Path, default=Path(__file__).resolve().parents[1]/"data_pipeline/eval_seed.tsv")
    args = parser.parse_args()
    measure(args.url, args.pairs)
