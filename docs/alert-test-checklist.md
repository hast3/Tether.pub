# Alert channel test checklist

Tether sends alerts to Telegram, ntfy, Discord, Slack, Microsoft Teams, email or any webhook. Unit tests only prove Tether sends the right request to a stand-in server. This list is for proving each one against the real service.

**For each channel:** Settings > Notification channels > Add. Fill the fields, Save, then click **Test**. A message "Tether test message: this channel is working." should arrive within a few seconds, and Test should say **Passed**.

**Send back, for every channel you try:** the channel name, **Passed** or **Failed**, whether the message really arrived, and if Failed the exact red text next to Test (it now includes the service's own reply, such as "chat not found"). Do not send tokens or webhook addresses; they are secret.

| Channel | Fields to fill | Where to get them |
|---|---|---|
| Telegram | Bot token (secret), Chat ID | Message @BotFather, send /newbot, copy the token. Send your new bot any message, then open `https://api.telegram.org/bot<TOKEN>/getUpdates` and copy `chat` > `id`. |
| ntfy | Server (`https://ntfy.sh`), Topic, Token (optional) | Pick a long random topic name, install the ntfy phone app and subscribe to that topic. No account needed on ntfy.sh. |
| Discord | Webhook address (secret) | Server settings > Integrations > Webhooks > New Webhook > Copy Webhook URL. |
| Slack | Webhook address (secret) | api.slack.com/apps > Create app > Incoming Webhooks > on > Add to workspace > copy the URL. |
| Teams | Webhook address (secret) | In the Teams channel: ... > Workflows > "Post to a channel when a webhook request is received" > copy the URL. (The old "Incoming Webhook" connector is retired.) |
| Email | Server, Port, Connection (ssl / starttls / none), User, From, To, Password (secret) | Your mail provider's SMTP settings. Port 587 + starttls or 465 + ssl. Gmail and Microsoft need an app password. |
| Any webhook | Webhook address (secret) | Any URL that accepts a POST. Tether sends JSON: `{"source":"tether","text":"...","time":...}`. |

## What is proven today

| Channel | State today | Needs |
|---|---|---|
| Telegram | Unit-tested; the same Telegram call ran live before channels existed | A free bot |
| ntfy | Unit-tested only, never sent to a real server | Nothing (free, no account) |
| Webhook | Unit-tested only | Nothing (webhook.site gives a free test address) |
| Email | Unit-tested against a fake mail server only | SMTP details |
| Discord | Unit-tested only | A Discord server you control |
| Slack | Unit-tested only | A Slack workspace you control |
| Teams | Unit-tested only; the message format was just changed to match the Workflows webhook, so it is the most likely to need a fix | A Microsoft 365 Teams channel |

Also worth one check with any working channel: **Which alerts go where** (untick the channel for one alert type, trigger or wait for it, confirm it is not sent).
