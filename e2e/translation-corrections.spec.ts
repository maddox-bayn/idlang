import {test,expect} from "@playwright/test";

test("the correction menu submits the source that produced the result and admins can approve it", async({page})=>{
  let admin=false;
  let item: Record<string,unknown>|null=null;
  let approved=false;
  await page.route(url=>url.pathname.startsWith("/api/"),async route=>{
    const req=route.request(), path=new URL(req.url()).pathname;
    let json:unknown={};
    if(path==="/api/auth/me")json={user:{id:"learner",username:"learner",display_name:"Learner",role:admin?"admin":"member"}};
    if(path==="/api/translate")json={translation:"Previous answer",model:"baseline"};
    if(path==="/api/corrections"){item=req.postDataJSON();json={received:true};}
    if(path==="/api/admin/corrections"){
      if(req.method()==="POST"){expect(req.postDataJSON()).toEqual({id:1,status:"approved"});approved=true;}
      else json=item&&!approved?[{...item,id:1,provenance:"User correction"}]:[];
    }
    if(path==="/api/admin/overview")json={accounts:0,users:1,drafts:0,posts:0};
    return route.fulfill({json});
  });
  await page.goto("/");
  const input=page.getByRole("textbox",{name:"Input Text"});
  await input.fill("Original sentence");
  await page.getByRole("button",{name:"Translate to Idoma",exact:true}).click();
  await expect(page.getByText("Previous answer")).toBeVisible();
  await input.fill("A different draft");
  await page.getByRole("button",{name:"Translation options"}).click();
  await page.getByRole("button",{name:"Correct model output"}).click();
  await page.getByLabel("Correct Idoma translation").fill("Reviewer suggestion");
  await page.getByRole("button",{name:"Send correction"}).click();
  await expect(page.getByText("Correction sent for admin review.")).toBeVisible();
  expect(item).toMatchObject({input:"Original sentence",original:"Previous answer",proposed:"Reviewer suggestion",language:"English"});
  admin=true;
  await page.goto("/admin#corrections");
  await page.getByRole("button",{name:"Approve for training"}).click();
  await expect(page.getByText("No pending corrections.")).toBeVisible();
});

test("failed speech playback preserves the translation and retry only requests audio",async({page})=>{
  let calls=0,plays=0;
  await page.route(url=>url.pathname.startsWith("/api/"),route=>{
    const path=new URL(route.request().url()).pathname;
    if(path==="/api/auth/me")return route.fulfill({json:{user:{id:"learner",username:"learner",display_name:"Learner",role:"member"}}});
    if(path==="/api/language-capabilities")return route.fulfill({json:{Idoma:{playback:true,recognition:false}}});
    if(path==="/api/translate"){calls++;return route.fulfill({json:{translation:"Olé"}});}
    if(path==="/api/speech/play"){plays++;return route.fulfill({status:503,json:{error:"Audio unavailable."}});}
    return route.fulfill({json:{}});
  });
  await page.goto("/");
  await page.getByRole("textbox",{name:"Input Text"}).fill("house");
  await page.getByRole("button",{name:"Translate to Idoma",exact:true}).click();
  await page.getByRole("button",{name:"Play translation",exact:true}).click();
  await expect(page.getByText("Olé",{exact:true})).toBeVisible();
  await page.getByRole("button",{name:"Retry playback"}).click();
  await expect.poll(()=>plays).toBe(2);
  expect(calls).toBe(1);
});
