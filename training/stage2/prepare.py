"""Prepare stage-two bilingual data while preserving evaluation membership."""
import argparse
import csv
import json
import shutil
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent))
from merge_reviewed_pairs import key, merge, pairs


def prepare(output, approved=None):
    sources = HERE / "sources"
    base = HERE.parent / "prepared"
    submitted = set()
    for path in sorted(sources.glob("Idlang-*")):
        with path.open(encoding="utf-8-sig", newline="") as handle:
            rows = csv.DictReader(handle) if path.suffix == ".csv" else json.load(handle)
            submitted.update((key(row["english"]), key(row["idoma"])) for row in rows)
    held_en, held_idu = set(), set()
    for split in ("dev", "test"):
        for en, idu in pairs(sources / f"inansco-{split}.jsonl", "english", "idoma"):
            held_en.add(key(en))
            held_idu.add(key(idu))
    output.mkdir(parents=True, exist_ok=True)
    if output.resolve() in (base.resolve(), sources.resolve()):
        raise ValueError("Use a separate output directory")
    import tempfile
    with tempfile.TemporaryDirectory(dir=output) as directory:
        temp = Path(directory)
        candidates = temp / "candidates.jsonl"
        checked_count = 0
        contributor_holdouts = 0
        with candidates.open("w", encoding="utf-8") as handle:
            for path in [sources / "source-checked.jsonl"] + ([approved] if approved else []):
                for en, idu in pairs(path, "english", "idoma"):
                    identity = key(en), key(idu)
                    if path != approved:
                        if identity not in submitted:
                            continue
                        checked_count += 1
                    if identity[0] in held_en or identity[1] in held_idu:
                        contributor_holdouts += 1
                        continue
                    handle.write(json.dumps({"english": en, "idoma": idu}, ensure_ascii=False) + "\n")
        counts = merge(base, candidates, temp / "train.jsonl")
        for split in ("dev", "test"):
            shutil.copyfile(base / f"{split}.jsonl", temp / f"{split}.jsonl")
        for split in ("train", "dev", "test"):
            (temp / f"{split}.jsonl").replace(output / f"{split}.jsonl")
    return dict(unique_submitted=len(submitted), source_checked_matches=checked_count,
                excluded_by_contributor_holdout=contributor_holdouts, **counts)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output", type=Path, required=True)
    parser.add_argument("--approved", type=Path, help="Optional private admin-approved JSONL export")
    args = parser.parse_args()
    print(json.dumps(prepare(args.output, args.approved), indent=2))
