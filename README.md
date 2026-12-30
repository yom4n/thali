# Thali

Thali is a food diary. You write what you ate. Thali calculates the calories, macros, vitamins and minerals.

> 2 roti dal n aloo gobi

Thali knows Hinglish and Indian food. It is for one person. You can open it on your phone and on your computer.

## Do a test of Thali on your computer

1. Install [Git](https://git-scm.com/downloads) and [Go](https://go.dev/dl/) 1.27 or newer.
2. Enter these commands:

   ```
   git clone https://github.com/yom4n/thali
   cd thali
   go run . try
   ```

3. Open the address that Thali shows.

This diary is only for a test. Thali writes it to a temporary folder.

## Install Thali

You must have:

- A Linux computer that is always on. It must have systemd, Git and Go 1.27 or newer.
- A [Tailscale](https://tailscale.com) account. Tailscale is a private network for your devices.

Do these steps:

1. Install Tailscale on the Linux computer and on your phone. Use the same account.
2. Enable [HTTPS certificates](https://tailscale.com/kb/1153/enabling-https) in Tailscale.
3. Enter these commands on the Linux computer:

   ```
   git clone https://github.com/yom4n/thali
   cd thali
   go build -o thali .
   sudo ./thali install
   ```

4. On your phone, open the address that Thali shows.
5. Open Settings and set your targets.

**To update Thali:** Enter `git pull`. Then enter the last two commands again.

**To update Thali automatically:** Enter `sudo ./thali install --follow`. Then Thali looks at this repository each minute and installs each new version. If a new version does not start, the version before it starts again. Use this function only if you trust this repository. To stop this function, enter `sudo ./thali follow off`.

**To remove Thali:** Enter `sudo ./thali uninstall`.

These two procedures do not delete your diary.

## Use Thali

Write a message and send it. These are examples:

| Message | Result |
|---|---|
| `half plate rajma chawal` | Thali calculates the quantity. |
| `nashte me 2 aloo ke parathe` | Thali adds the food to breakfast. |
| `yesterday dinner 2 slices pizza` | Thali adds the food to the correct day. |
| `1 packet too yumm chips` | Thali gets the values from the label. |
| `yoga bar 20g protein` | Thali uses your value for the protein. |

To change or remove a food, tap it.

## Unknown foods

Thali finds packaged foods in Open Food Facts. For other unknown foods, Thali can use Gemini or Claude. To use one of them, add your key in Settings.

- Gemini can search the web with Google. Google permits this only for a key with billing. The first 5,000 searches in a month are free.
- If the key cannot search, Gemini gives an estimate from its memory. Claude also gives an estimate from its memory.

Thali shows you the answer and asks you if it is correct. Select **Yes, right** or **No**. Thali learns the food only after you select **Yes, right**.

If you do not add a key, you must enter the values.

The button at the top shows how many Gemini requests remain today. Tap it to see the requests and the tokens. Google does not send its limits to programs. Thus, you must enter your limits on that page one time.

We did not do a test of these functions with a real key.

## Privacy

- Your diary stays on your Linux computer, in `/var/lib/private/thali`.
- Only your Tailscale account can open it.
- Open Food Facts gets only the name of the food.
- Gemini or Claude gets only the message with the unknown food, and the names of similar foods.
- If your Gemini key is free, Google can read that message.

## Food data

The values are estimates. They are not medical advice. The data is from these sources:

- [USDA FoodData Central](https://fdc.nal.usda.gov/): public domain.
- [Open Food Facts](https://openfoodfacts.org): ODbL licence.
- [Indian Nutrient Databank](https://github.com/lindsayjaacks/Indian-Nutrient-Databank-INDB-): no licence file. Speak to the authors before you use this data.

## Tests

Enter `go test ./...`. The folder `e2e` contains more tests. The first lines of each file tell you how to start it.
