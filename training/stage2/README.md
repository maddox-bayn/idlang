# English–Idoma stage-two training

[Open the notebook in Colab](https://colab.research.google.com/github/maddox-bayn/idlang/blob/main/training/stage2/train_colab.ipynb). Select a GPU runtime, run the install cell, restart the session, then run the remaining cells. Drive stores checkpoints, the data hashes, the repository commit and the final model. Use a new run name when changing the data or hyperparameters. For private admin-approved corrections, set the optional export path in the dataset cell. The notebook trains text translation in both directions. Speech requires separately transcribed recordings.

## Data and selection

The five uploaded source files are stored unchanged under `sources/`, with the download suffix removed. Across the CSVs and combined JSON they describe 1,149 distinct bilingual pairs after whitespace, case and Unicode normalization. Preserve the source, dialect, confidence and template annotations when reviewing them.

The earlier source-checked bilingual file contained 93 pairs in both directions. The English-first copy here is used only when it exactly matches a submitted pair. Source matching is a curation signal. Native-speaker validation and source licensing should be checked before distributing a trained model. New or amended model outputs enter through the approved admin export.

From Inansco’s PR #22, commit `ebf410c`, the 567-row source corpus is preserved for review and the two 16-row held-out splits are preserved for evaluation. The previous application migration already stages the three explicitly confirmed or corrected contributor entries for admin review. The branch's training split loses provenance and the script forces BF16 and tokenizes target labels in source mode. The Colab notebook uses the existing Idoma checkpoint, direction-specific label encoding and GPU-dependent precision.

## Reproduce the snapshot

From the project root run:

    python training/stage2/prepare.py --output /tmp/idlang-stage2

With the five uploads and no additional admin export, 93 reviewed-source pairs match, three overlap the contributor holdouts, and 90 are added to 26,358 existing training pairs. The final snapshot has 26,448 training, 3,081 development and 1,554 test pairs before token-length filtering. The notebook reports actual retained counts. It also reports the small Otukpo evaluation separately from Bible results. Related dialogue templates limit how much that small evaluation establishes about general conversation.

The parent model is pinned to `emoduh/nllb-eng-idoma@fe49770bc4c6a220c4fcd64d5c91cff52d3f7d1e`. The candidate checkpoint is saved to Drive. Compare both directions with the parent on the same held-out examples and obtain speaker review before deploying.
