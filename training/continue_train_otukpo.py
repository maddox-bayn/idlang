# training/continue_train_otukpo.py
# Stage 2: Otukpo everyday Idoma
# READ from: emoduh/nllb-eng-idoma (teammate, Bible model)
# WRITE to: Inansco/nllb-eng-idoma-otukpo (your model)
# Run in COLAB (GPU)

import json, argparse, torch
from datasets import Dataset
from transformers import AutoTokenizer, AutoModelForSeq2SeqLM, DataCollatorForSeq2Seq, Seq2SeqTrainingArguments, Seq2SeqTrainer

BASE = "emoduh/nllb-eng-idoma"
YOUR_MODEL = "Inansco/nllb-eng-idoma-otukpo"
SRC_LANG = "eng_Latn"
TGT_LANG = "idu_Latn"

def load_jsonl(path):
    return [json.loads(l) for l in open(path, encoding="utf-8") if l.strip()]

def build_examples(rows):
    exs = []
    for r in rows:
        exs.append({"src": r["english"], "tgt": r["idoma"], "src_lang": SRC_LANG, "tgt_lang": TGT_LANG})
        exs.append({"src": r["idoma"], "tgt": r["english"], "src_lang": TGT_LANG, "tgt_lang": SRC_LANG})
    return exs

def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--epochs", type=int, default=8)
    ap.add_argument("--lr", type=float, default=1e-5)
    ap.add_argument("--push", action="store_true", help="Push to Inansco hub after training")
    args = ap.parse_args()

    tok = AutoTokenizer.from_pretrained(BASE)
    model = AutoModelForSeq2SeqLM.from_pretrained(BASE, torch_dtype=torch.float16)
    print("Loaded base:", BASE)

    train_rows = load_jsonl("training/otukpo/train.jsonl")
    dev_rows = load_jsonl("training/otukpo/dev.jsonl")
    print(f"Otukpo train pairs: {len(train_rows)} -> {len(train_rows)*2} examples")
    print(f"Otukpo dev pairs: {len(dev_rows)}")

    def tokenize(ex):
        tok.src_lang = ex["src_lang"]
        tok.tgt_lang = ex["tgt_lang"]
        mi = tok(ex["src"], truncation=True, max_length=128)
        with tok.as_target_tokenizer():
            mi["labels"] = tok(ex["tgt"], truncation=True, max_length=128)["input_ids"]
        return mi

    train_ds = Dataset.from_list(build_examples(train_rows)).map(tokenize, remove_columns=["src","tgt","src_lang","tgt_lang"])
    dev_ds = Dataset.from_list(build_examples(dev_rows)).map(tokenize, remove_columns=["src","tgt","src_lang","tgt_lang"])

    targs = Seq2SeqTrainingArguments(output_dir="training/otukpo-checkpoint", per_device_train_batch_size=8, per_device_eval_batch_size=8, gradient_accumulation_steps=2, num_train_epochs=args.epochs, learning_rate=args.lr, warmup_ratio=0.1, logging_steps=5, eval_strategy="epoch", save_strategy="epoch", save_total_limit=2, predict_with_generate=True, fp16=True, report_to="none")
    trainer = Seq2SeqTrainer(model=model, args=targs, train_dataset=train_ds, eval_dataset=dev_ds, data_collator=DataCollatorForSeq2Seq(tok, model=model), tokenizer=tok)
    trainer.train()
    trainer.save_model("training/otukpo-final")
    tok.save_pretrained("training/otukpo-final")
    print("Saved locally -> training/otukpo-final")
    if args.push:
        print(f"Pushing to {YOUR_MODEL} ...")
        model.push_to_hub(YOUR_MODEL)
        tok.push_to_hub(YOUR_MODEL)
        print("Pushed to", YOUR_MODEL)

if __name__ == "__main__":
    main()
