import {useEffect,useState} from "react";
import {pendingCorrections,decideCorrection,trainingExportURL,type PendingCorrection} from "../api/socialClient";

export default function CorrectionReview(){
  const [rows,setRows]=useState<PendingCorrection[]>([]);
  const [revision,refresh]=useState(0);
  const [busy,setBusy]=useState(false);
  const [error,setError]=useState("");
  useEffect(()=>{
    let active=true;
    setBusy(true);setError("");
    pendingCorrections().then(rows=>{if(active)setRows(rows);}).catch(err=>{if(active)setError(err.message);}).finally(()=>{if(active)setBusy(false);});
    return ()=>{active=false};
  },[revision]);
  async function decide(id:number,status:"approved"|"rejected"){
    setBusy(true);
    try{await decideCorrection(id,status);refresh(v=>v+1);}
    catch(err){setError(err instanceof Error?err.message:"Could not save review.");setBusy(false);}
  }
  return <section className="space-y-4"><h2 className="text-xl">Translation corrections</h2>
    <a className="underline" href={trainingExportURL}>Download approved training pairs (JSONL)</a>
    <button className="ml-4 underline" disabled={busy} onClick={()=>refresh(v=>v+1)}>Refresh queue</button>
    {error && <p role="alert">{error}</p>}
    {busy && <p role="status">Loading…</p>}
    {!busy && !error && !rows.length && <p>No pending corrections.</p>}
    {rows.map(row=><article key={row.id} className="space-y-2 rounded-lg border border-red-900 p-4">
      <p>{row.language} source · {row.input}</p>
      {row.original && <p>Original output · {row.original}</p>}
      <p>Proposed {row.language==="English"?"Idoma":"English"} · {row.proposed}</p>
      <p className="text-xs text-neutral-400">{row.provenance} {row.model}</p>
      <button className="rounded bg-red-800 px-3 py-1" disabled={busy} onClick={()=>void decide(row.id,"approved")}>Approve for training</button>
      <button className="ml-3 underline" disabled={busy} onClick={()=>void decide(row.id,"rejected")}>Reject</button>
    </article>)}
  </section>;
}
