package web

import "embed"

//go:embed index.html app.js style.css workspace.css theme.css services.css project-services.css project-git.css release-cards.css build-jobs.css confirm-dialog.css js/*.js
var Files embed.FS
