# Thali

A food diary for one person. Text what you ate, the way you would text a friend, and it lands in the right meal with calories, macros, vitamins and minerals.

> 2 roti dal n aloo gobi, chai at 5

It runs on the ProBook, next to the job agent and the planner, and opens on the phone and the laptop through Tailscale. **Home** links to it.

| | |
|---|---|
| Address | `https://<probook>.ts.net:8445`, only for the owner's own Tailscale account |
| On the ProBook | service `thali`, 127.0.0.1:8769, program in `/opt/thali`, diary in `/var/lib/private/thali/thali.db`, a backup for each of the last 14 days in `backup/` beside it |
| Install, or bring up to date | `install\build.ps1`, then `install\deploy.ps1`. The first time it asks for the name of the ProBook in Tailscale. It also brings Home up to date (`panes`, next to this folder) |
| Try it on this laptop | `out\thali.exe try` |

## What it understands

- Hinglish, bad spelling, several foods and several meals in one message: `nashte me 2 aloo ke parathe dahi ke saath, lunch rajma chawal`.
- Amounts: `half plate`, `1.5 katori`, `200g`, `2-3 rotis`, `3 egg omelette`, `dhai roti`. Without one it takes the usual amount.
- Times and days: `at 1:30`, `2 baje`, `30 min ago`, `yesterday dinner`, `kal raat ko`, `same as yesterday`. Until 5 in the morning it is still the evening before.
- Packaged foods: `1 packet too yumm chips` gets the numbers of its label from Open Food Facts. When flavours differ and you did not say which, it takes the closest one and asks.
- What it does not know, it says. What is on no label, it asks Claude or Gemini about when there is a key, and remembers the answer. Without, it asks you.
- It learns: a heavier roti, what "sabzi" means here, a food with the numbers from its pack.

## Where the numbers come from

`tools/foods.txt` is the list of 300 everyday foods with their names, portions and source. `tools/build_foods.py` turns it into the table, with about 5,600 more foods for searching.

- [USDA FoodData Central](https://fdc.nal.usda.gov/) (SR Legacy, FNDDS): public domain.
- Home dishes are worked out from raw ingredients, written out in `foods.txt`. These recipes are this project's own idea of ordinary North Indian home cooking. Tap a food to see its recipe.
- [Indian Nutrient Databank](https://github.com/lindsayjaacks/Indian-Nutrient-Databank-INDB-) (Vijayakumar et al., 2024) for more Indian dishes. 301 of its 1,014 recipes are left out: fried ones count all the oil in the pan (a samosa of 577 kcal in 100 g), boiled ones the water. It has no licence file, so **keep this repository private**.
- Labels of packaged foods from [Open Food Facts](https://openfoodfacts.org) (ODbL), with their barcodes in `foods.txt`. Others are looked up there when you first eat them (`internal/label`), at most 8 times a minute, and kept. People type these in, so numbers that cannot be right are refused, and one that stands apart from its sister products has to be confirmed. Labels seldom list vitamins.
- Daily needs: ICMR-NIN 2020, tables 3 and 4. Sodium and potassium: WHO.

[FatSecret](https://platform.fatsecret.com/) was looked at too. Its free API has only foods from the USA, and what it answers must be [deleted within 24 hours](https://platform.fatsecret.com/docs/guides/storable-data), which a diary cannot do.

Portions are the largest error: a katori is taken as 150 g. Correct the weight of what you eat often, once. American bread and cereals are fortified, so iron and folate from them can be too high.

## Why not an app that exists

Looked at on 2026-12-27. All of these are good, and none is made for "2 roti dal".

- [NutriTrace](https://github.com/TraceApps/nutritrace) is the closest: one container, a web app, text logging. Its code matches what you type to packaged products and counts "a bowl" as one product portion, or 100 g. Every message is typed, parsed, reviewed and added.
- [SparkyFitness](https://github.com/CodeWithCJ/SparkyFitness) does far more than food, needs several services, and calls itself source-available, not open source. None of the food databases it lists is Indian.
- [openCalory](https://github.com/luukdebruin/openCalory) can break down a described meal with AI. Its catalogue is from the USA and Canada.
- [FitDrift](https://github.com/gustawdaniel/fitdrift) is in Polish. [OpenNutriTracker](https://github.com/simonoppowa/OpenNutriTracker) and [Kateki](https://github.com/antomanc/kateki) are phone apps, so there is nothing for the laptop.

## Safety

Only the owner's Tailscale account gets in, websites cannot write, and the page loads nothing from elsewhere. The service has a user of its own and sees neither the home folders nor the other apps. Open Food Facts gets the name of a packaged food, or of one that is in no table, and nothing about you. The AI gets the message and nothing else; Google may read what its free tier gets. The key is in `/etc/thali-ai.env`, readable by root only.

## Tests

```
go test ./...                          the parser, the diary, labels and the AI with stand-ins
python e2e/ui.py                       the app in Chrome, on two devices, without a connection, and how smooth it is
python e2e/look.py                     pictures of every screen
bash e2e/rehearse.sh 24.04             the installation, in a container like the ProBook
```

Not proven yet: a real Claude or Gemini key, and the real phone.
