import {useEffect,useRef,useState} from "react";
import {translationClient} from "../api/translationClient";

export default function PidginOutput({english,canPlay}:{english:string;canPlay:boolean}){
  const [text,setText]=useState("");
  const [audio,setAudio]=useState("");
  const [busy,setBusy]=useState(false);
  const [error,setError]=useState("");
  const request=useRef<AbortController|null>(null);
  useEffect(()=>()=>request.current?.abort(),[]);
  useEffect(()=>()=>{if(audio)URL.revokeObjectURL(audio);},[audio]);
  async function run(){
    if (busy) return;
    const ctl=new AbortController();request.current=ctl;setBusy(true);setError("");
    try{
      if(!text){
        const result=await translationClient.translateText(english,"English","Nigerian Pidgin",ctl.signal);
        if(!ctl.signal.aborted)setText(result.translation);
      }else{
        const blob=await translationClient.playback(text,"Nigerian Pidgin",ctl.signal);
        if(!ctl.signal.aborted)setAudio(URL.createObjectURL(blob));
      }
    }catch(e){if(!ctl.signal.aborted)setError(e instanceof Error?e.message:"Pidgin output unavailable.");}
    finally{if(!ctl.signal.aborted)setBusy(false);}
  }
  return <div className="mt-4 space-y-2">{text && <p><strong>Nigerian Pidgin</strong> · {text}</p>}
    {(!text || canPlay) && <button className="rounded border border-red-900 px-3 py-1" disabled={busy} onClick={()=>void run()}>{busy?"Preparing…":text?"Play Nigerian Pidgin":"Translate to Nigerian Pidgin"}</button>}
    {audio && <audio controls src={audio}/>}
    {error && <p role="alert">{error}</p>}
  </div>;
}
