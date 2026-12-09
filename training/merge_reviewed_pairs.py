"""Build a new training snapshot from approved admin JSONL and the existing splits."""
import argparse
import json
import os
import tempfile
import unicodedata
from pathlib import Path


def key(value):
    return unicodedata.normalize("NFC", " ".join(value.split())).casefold()


def pairs(path, en, idu):
    with path.open(encoding="utf-8") as handle:
        for number, line in enumerate(handle, 1):
            row = json.loads(line)
            if not all(isinstance(row.get(k), str) and row[k].strip() for k in (en, idu)):
                raise ValueError(f"Invalid bilingual pair at {path}:{number}")
            yield row[en].strip(), row[idu].strip()


def merge(prepared, approved, output):
    training, dev, test = (prepared / name for name in ("train.jsonl", "dev.jsonl", "test.jsonl"))
    if output.resolve() in {p.resolve() for p in (training, dev, test, approved)}:
        raise ValueError("Choose a separate output snapshot.")
    held_en, held_idu = set(), set()
    for split in (dev, test):
        for en, idu in pairs(split, "eng_Latn", "idu_Latn"):
            held_en.add(key(en))
            held_idu.add(key(idu))
    smoke = Path(__file__).resolve().parents[1] / "data_pipeline/eval_seed.tsv"
    for line in smoke.read_text(encoding="utf-8").splitlines():
        if line.strip() and not line.startswith("#"):
            en, idu, *_ = line.split("\t")
            held_en.add(key(en))
            held_idu.add(key(idu))
    seen = set()
    counts = {"base": 0, "added": 0, "duplicate": 0, "held_out": 0}
    tmp = None
    try:
        with tempfile.NamedTemporaryFile(mode="w", encoding="utf-8", dir=output.parent, delete=False) as out:
            tmp = Path(out.name)
            for stage, rows in (("base", pairs(training, "eng_Latn", "idu_Latn")),
                                ("added", pairs(approved, "english", "idoma"))):
                for en, idu in rows:
                    identity = key(en), key(idu)
                    if stage == "added" and (identity[0] in held_en or identity[1] in held_idu):
                        counts["held_out"] += 1
                        continue
                    if stage == "added" and identity in seen:
                        counts["duplicate"] += 1
                        continue
                    seen.add(identity)
                    counts[stage] += 1
                    out.write(json.dumps({"eng_Latn": en, "idu_Latn": idu}, ensure_ascii=False) + "\n")
        os.replace(tmp, output)
    finally:
        if tmp:
            tmp.unlink(missing_ok=True)
    return counts


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--prepared", type=Path, default=Path(__file__).parent / "prepared")
    parser.add_argument("--approved", required=True, type=Path)
    parser.add_argument("--output", required=True, type=Path)
    args = parser.parse_args()
    print(json.dumps(merge(args.prepared, args.approved, args.output)))
