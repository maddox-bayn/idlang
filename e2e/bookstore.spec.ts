import {test, expect} from "@playwright/test";

test("mobile readers preview, pay and return to their personal bookshelf", async ({page}) => {
  await page.setViewportSize({width:390,height:844});
  const book = {id:"stories", title:"Stories of Otukpo",author:"Ada",uploaded_by:"seller",price_kobo:200000,
    sample_text:"Chapter one",status:"published",locked:true};
  let paid = false;
  await page.route("https://checkout.paystack.com/**",route => route.fulfill({body:"Test checkout"}));
  await page.route(url => url.pathname.startsWith("/api/"),route => {
    const url = new URL(route.request().url());
    const current = paid ? {...book,locked:false,owned:true,has_file:true,file_url:"/api/library/stories/file"} : book;
    let json: unknown = {};
    switch(url.pathname) {
      case "/api/auth/me": json={user:{id:"reader",role:"member",username:"reader",display_name:"Reader"}};break;
      case "/api/library": json={items:[current],total:1,limit:24};break;
      case "/api/library/stories":json=current;break;
      case "/api/store/checkout":
        expect(route.request().postDataJSON()).toEqual({id:book.id});
        json={url:"https://checkout.paystack.com/example",state:"pending"};break;
      case "/api/store/verify":
        expect(url.searchParams.get("reference")).toBe("book-example");
        paid=true;json={state:"paid"};break;
    }
    return route.fulfill({json});
  });
  await page.goto("/?view=library");
  await page.getByRole("button",{name:"Bookstore",exact:true}).click();
  await page.getByText("Preview & buy").click();
  await expect(page.getByText("Chapter one")).toBeVisible();
  await expect(page.getByRole("link",{name:/Download/})).toHaveCount(0);
  await page.getByRole("button",{name:"Buy for ₦2,000"}).click();
  await page.waitForURL("https://checkout.paystack.com/example");
  await page.goto("/?view=library&reference=book-example");
  await expect(page.getByRole("button",{name:"My purchases"})).toHaveAttribute("aria-pressed","true");
  await expect(page.getByRole("link",{name:"Download"})).toBeVisible();
  await page.getByText("Publish or sell").click();
  await page.getByLabel("Sell this digital book").check();
  await expect(page.getByLabel("Price in naira")).toBeVisible();
  await expect(page.getByLabel("Free sample for readers")).toHaveAttribute("required","");
});
