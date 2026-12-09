import json
import tempfile
import unittest
from pathlib import Path

from merge_reviewed_pairs import merge


class ReviewedSnapshotTests(unittest.TestCase):
    def test_preserves_base_and_excludes_duplicates_and_evaluation_inputs(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            def write(name, rows):
                path = root / name
                path.write_text("".join(json.dumps(row) + "\n" for row in rows))
                return path
            write("train.jsonl", [{"eng_Latn": "base", "idu_Latn": "base-idu"}])
            write("dev.jsonl", [{"eng_Latn": "held", "idu_Latn": "held-idu"}])
            write("test.jsonl", [])
            approved = write("approved.jsonl", [
                {"english": en, "idoma": idu} for en, idu in [
                    ("base", "base-idu"), ("new", "new-idu"), ("new", "new-idu"),
                    ("other", "held-idu"), ("water", "new-reading"),
                ]
            ])
            output = root / "next.jsonl"
            self.assertEqual(merge(root, approved, output),
                             {"base": 1, "added": 1, "duplicate": 2, "held_out": 2})
            original = output.read_bytes()
            approved.write_text("invalid json")
            with self.assertRaises(ValueError):
                merge(root, approved, output)
            self.assertEqual(output.read_bytes(), original)
