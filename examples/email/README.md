# Notification emails

Build Clicky with `make build` and run this command from the repository root to preview [the example](notification.yaml). The command writes a standalone HTML email without sending mail. Replace the example host with your public instance URL for working links and a visible logo.

```sh
./clicky --input-format yaml --format email --output notification.html examples/email/notification.yaml
```

Set `kind` to `EmailNotification` in JSON or YAML to select the layout. Ordinary input uses Clicky's standard email formatting. Go callers can pass a typed notification directly.

```go
import (
    "github.com/flanksource/clicky/formatters"
    "github.com/flanksource/clicky/formatters/email"
)

func reviewEmail() (string, error) {
    return formatters.NewFormatManager().FormatWithOptions(formatters.FormatOptions{Format: "email"}, email.Notification{
        Title: "Review requested",
        Action: &email.Link{Label: "Open review", URL: "https://example.org/reviews/42"},
    })
}
```

Only `title` is required. Supply plain text for all labels and messages. Clicky escapes the text and accepts absolute HTTP or HTTPS links without credentials.

- `brand` sets the name, optional logo URL and six-digit hex color for links and buttons. The name doubles as logo alt text.
- `context` supplies a label and optional URL for the breadcrumb and logo. `topic` names the subject beside it.
- `card.title` supplies a label and optional URL. Add a `badge`, bold `lead`, and `text`. Use label and value pairs in `details` for separate rows and `metadata` for inline fields.
- `comment.author` supplies the display name and avatar initials. The formatter preserves whitespace across `parts` and highlights text marked with `mention: true`.
- `action` requires a label and URL for the button. `footer` explains delivery and `footerLink` appends a label with an optional URL.
