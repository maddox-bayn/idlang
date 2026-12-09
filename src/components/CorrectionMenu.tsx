import {useState} from "react";
import {submitCorrection,type CorrectionDraft} from "../api/socialClient";

export default function CorrectionMenu({language,input,original,model,onRequireAuth}:Omit<CorrectionDraft,"proposed"> & {onRequireAuth?:()=>void}) {
  const [menu,setMenu]=useState(false);
  const [editing,setEditing]=useState(false);
  const [proposed,setProposed]=useState("");
  const [status,setStatus]=useState("");
  const [busy,setBusy]=useState(false);
  async function send(){
    if(busy || !proposed.trim()) return;
    setBusy(true);setStatus("");
    try{
      await submitCorrection({language,input,original,model,proposed});
      setStatus("Correction sent for admin review.");setEditing(false);setProposed("");
    }catch(err){setStatus(err instanceof Error ? err.message : "Could not send correction.");}
    finally{setBusy(false);}
  }
  return <div className="mt-2 text-sm">
    <button type="button" aria-label="Translation options" aria-expanded={menu} className="rounded px-2 text-red-200" onClick={()=>setMenu(!menu)}>•••</button>
    {menu && <button type="button" className="block rounded border border-red-900 px-3 py-2" onClick={()=>{setMenu(false);if(onRequireAuth)onRequireAuth();else {setEditing(true);setStatus("");}}}>Correct model output</button>}
    {editing && <div className="space-y-2">
      <label className="block">Correct {language==="English"?"Idoma":"English"} translation
        <textarea className="block w-full rounded bg-neutral-900 p-2" maxLength={5000} value={proposed} onChange={e=>setProposed(e.target.value)}/>
      </label>
      <p className="text-xs text-neutral-400">Sending shares this source text and correction with Idlang administrators for review and future model training.</p>
      <button type="button" disabled={busy || !proposed.trim() || proposed.trim()===original} className="rounded bg-red-800 px-3 py-1" onClick={()=>void send()}>Send correction</button>
      <button type="button" disabled={busy} onClick={()=>setEditing(false)} className="ml-2">Cancel</button>
    </div>}
    {status && <p role="status">{status}</p>}
  </div>;
}
