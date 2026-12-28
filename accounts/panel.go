package main

func returnHTML() string {
	name, mark := "LANBridge", "/link.svg"
	if database == "scribbly" {
		name, mark = "Scribbly", "/mark.svg"
	}
	return `<!doctype html><html lang="en"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>Return to ` + name + `</title><link rel="stylesheet" href="/account.css"></head>
<body class="google-return"><main><img src="` + mark + `" width="76" height="76" alt="">
<h1>Return to ` + name + `</h1><p>You can close this window and continue in the tab where you started.</p></main>
<script src="/google-close.js"></script></body></html>`
}

func accountHTML(open bool) string {
	registration := "closed"
	if open {
		registration = "open"
	}
	name, extra := "LANBridge", `<script defer src="/remote.js"></script>`
	if database == "scribbly" {
		name = "Scribbly"
		extra = `<script defer src="/sync.js"></script>`
	}
	return `<link rel="stylesheet" href="/account.css">
 <script defer data-product="` + name + `" data-register="` + registration + `" src="/panel.js"></script>` + extra + `
 <script defer src="/product.js"></script><script defer src="/account.js"></script>`
}
