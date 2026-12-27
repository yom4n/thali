"""Makes internal/food/foods.json.gz from the published tables and tools/foods.txt.

python tools/build_foods.py DATA
  DATA/sr      USDA SR Legacy 2018-04, csv        https://fdc.nal.usda.gov/download-datasets
  DATA/fndds   USDA FNDDS 2024-10-31, csv         (same page)
  DATA/INDB.xlsx  Indian Nutrient Databank        https://github.com/lindsayjaacks/Indian-Nutrient-Databank-INDB-
Needs openpyxl. Stops when a value cannot be right, instead of writing it."""
import csv, gzip, json, re, sys
from pathlib import Path

import openpyxl

HERE = Path(__file__).parent
KEYS = ["kcal", "p", "c", "f", "fib", "sug", "sat", "na", "k", "ca", "fe", "mg", "zn", "va", "vc", "vd", "b12", "fol"]
SR = [1008, 1003, 1005, 1004, 1079, 2000, 1258, 1093, 1092, 1087, 1089, 1090, 1095, 1106, 1162, 1114, 1178, 1177]
FN = [208, 203, 205, 204, 291, 269, 606, 307, 306, 301, 303, 304, 309, 320, 401, 328, 418, 417]
RAW = {  # what the recipes are made of: USDA's raw foods
    "atta": 168893, "maida": 169761, "suji": 168933, "besan": 174288, "makki": 170290, "bajra": 169702, "jowar": 168943, "rice": 169756, "oats": 173904,
    "sabudana": 169717, "soya": 174275, "toor": 172436, "moong": 174256, "masoor": 174284, "chana": 173756, "rajma": 175193, "urad": 174259,
    "onion": 170000, "tomato": 170457, "potato": 170026, "cauliflower": 169986, "bhindi": 169260, "peas": 170419, "spinach": 168462, "carrot": 170393,
    "cabbage": 169975, "baingan": 169228, "capsicum": 170427, "lauki": 169232, "karela": 168393, "pumpkin": 168448, "beans": 169961, "mooli": 168451,
    "mushroom": 169251, "corn": 169998, "coriander": 169997, "lemon": 167747, "tamarind": 167763, "coconut": 170169, "peanut": 172430, "cashew": 170162,
    "curd": 171284, "milk": 172217, "cream": 170859, "ghee": 173412, "butter": "F2710155", "oil": 171017, "mustard-oil": 172337, "sugar": 169655, "salt": 173468,
    "chicken-thigh": 173627, "chicken-breast": 171077, "mutton": 174315, "fish": 174186, "egg": "S171287", "bread": "F2707598", "noodles": "F2708352", "pasta": "F2708357",
    "cornflakes": "F2708453", "granola": "F2708461", "mayo": "F2710204", "cheese-hard": "F2705709", "banana": 173944, "apple": "F2709215", "papaya": "F2709246",
    "pomegranate": "F2709267", "strawberry": "F2709283", "mango": "F2709242", "cucumber": "F2709784", "almond": "F2707489", "walnut": "F2707531", "raisin": "F2709212",
    "makhana": 170149, "milk-powder": "S173454", "cornflour": "S169698"}
LABELS = {  # printed on the pack; calcium where the pack or IFCT 2017 gives it
    "paneer": ([312, 20, 4, 24, 0, 4, 14.4, 24, 90, 480, 0.3, 20, 2.5, 200, 0, None, 0.7, 25], "Label of Amul Malai Paneer, 8901262180115"),
    "maggi": ([384, 8.2, 59.6, 12.5, 2.9, 1.8, 8.2, 1000, None, None, None, None, None, None, None, None, None, None], "Label of Maggi 2-minute Masala, 8901058023787"),
    "cheese": ([311, 20, 1.5, 25, 0, 1.5, 16, 1200, 90, 650, 0.3, 25, 3, 220, 0, None, 1.2, 15], "Label of Amul Cheese Slices, 8901262020015"),
    "butter": ([724, 1, 0, 80, 0, 0, 48, 836, 24, 24, 0, 2, 0.1, 650, 0, None, 0.2, 3], "Label of Amul Butter, 8901262010016")}
# One word that must be in USDA's name for it. A mistyped number once made milk powder out of mustard.
CALLED = {"atta": "whole-grain", "maida": "white, all-purpose", "suji": "semolina", "besan": "besan", "makki": "corn flour", "bajra": "millet", "jowar": "sorghum", "sabudana": "tapioca",
          "soya": "soy flour", "toor": "pigeon", "moong": "mung beans", "masoor": "lentils", "chana": "chickpeas", "rajma": "kidney", "urad": "mungo", "bhindi": "okra", "spinach": "spinach",
          "baingan": "eggplant", "capsicum": "peppers", "lauki": "calabash", "karela": "bitter gourd", "mooli": "radish", "curd": "yogurt", "ghee": "butter oil", "mustard-oil": "oil, mustard",
          "chicken-thigh": "thigh", "chicken-breast": "breast", "mutton": "lamb", "cheese-hard": "cheddar", "makhana": "lotus", "milk-powder": "milk, dry", "cornflour": "cornstarch", "beans": "snap",
          "mayo": "mayonnaise", "strawberry": "strawberr", "cornflakes": "corn flakes"}
UNCOOKED = {"salad", "fruit-salad", "lassi", "buttermilk", "nimbu-pani", "sugarcane-juice", "raita", "cucumber-raita", "banana-shake", "mango-shake", "smoothie", "sattu", "mixed-nuts",
            "mango-drink", "green-chutney", "sweet-curd", "cold-coffee"}
COMMON = set("grilled toasted curry fried baked sweet salted plain boiled roasted steamed stuffed mixed spicy instant whole large small style indian english chinese with without tomato potato onion green white black brown fresh".split())       # not names of a dish
LOSS = {"vc": 0.5, "fol": 0.7}          # what cooking leaves of the two that suffer most (USDA retention factors, rounded)


def rows(path):
    with open(path, encoding="utf-8") as f:
        yield from csv.DictReader(f)


def usda(folder, ids):
    names = {r["fdc_id"]: r["description"] for r in rows(folder / "food.csv")}
    want = {str(i): n for n, i in enumerate(ids)}
    per = {i: [None] * len(ids) for i in names}
    for r in rows(folder / "food_nutrient.csv"):
        if r["nutrient_id"] in want and r["fdc_id"] in per:
            per[r["fdc_id"]][want[r["nutrient_id"]]] = float(r["amount"] or 0)
    return names, per


def main(data):
    sr_names, sr = usda(next((data / "sr").glob("*/food.csv")).parent, SR)
    fdir = next((data / "fndds").glob("*/food.csv")).parent
    fn_names, fn = usda(fdir, FN)
    sheet = list(openpyxl.load_workbook(data / "INDB.xlsx", read_only=True).active.iter_rows(values_only=True))
    indb = {r[0]: dict(zip(sheet[0], r)) for r in sheet[1:]}

    def from_indb(code):
        r = indb[code]
        g = lambda k: float(r[k] or 0)
        # INDB has no B12, and its vitamin D comes from plant values nobody else confirms: both stay unknown. Carotenoids count 1:24 as vitamin A.
        return [g("energy_kcal"), g("protein_g"), g("carb_g"), g("fat_g"), g("fibre_g"), g("freesugar_g"), g("sfa_mg") / 1000, g("sodium_mg"), g("potassium_mg"), g("calcium_mg"),
                g("iron_mg"), g("magnesium_mg"), g("zinc_mg"), g("vita_ug") + g("carotenoids_ug") / 24, g("vitc_mg"), None, None, g("folate_ug")]

    done, foods, combos, problems = {}, [], [], []
    for name, ref in RAW.items():
        said = (fn_names if str(ref).startswith("F") else sr_names).get(str(ref).lstrip("FS"), "nothing")
        if CALLED.get(name, name.rstrip("s")) not in said.lower():
            problems.append(f"{name} is {ref}, which USDA calls '{said}'")

    def ingredient(name):
        if name.startswith("@"):
            return done[name[1:]]
        if name in LABELS and name != "butter":
            return LABELS[name][0]
        ref = RAW[name]
        return (fn if str(ref).startswith("F") else sr)[str(ref).lstrip("FS")]

    def source(fid, src):
        """(per 100 g, where from, what it is made of)"""
        kind, rest = src[0], src[1:].strip()
        if kind == "F":
            return fn[rest], "USDA, " + fn_names[rest], ""
        if kind == "S":
            return sr[rest], "USDA, " + sr_names[rest], ""
        if kind == "I":
            return from_indb(rest), "Indian Nutrient Databank, " + indb[rest]["food_name"], ""
        if kind == "O":
            return LABELS[rest][0], LABELS[rest][1], ""
        if kind == "M":
            values, _, pack = rest.partition("@")
            v = [float(x) if x.strip() else None for x in values.split(",")]
            return v + [None] * (len(KEYS) - len(v)), f"Label of {pack.strip()}" if pack else "Typical label", ""
        parts, out = rest.rsplit(">", 1)
        out, total, made = float(out), [0.0] * len(KEYS), []
        for p in parts.split(","):
            name, grams = p.strip().rsplit(" ", 1)
            per = ingredient(name)
            for i, v in enumerate(per):
                total[i] += (v or 0) * float(grams) / 100
            made.append(f"{grams} g {name.lstrip('@').replace('-', ' ')}")
        for k, keep in LOSS.items():
            total[KEYS.index(k)] *= 1 if fid in UNCOOKED else keep
        return [v / out * 100 for v in total], "Worked out from its ingredients", f"{', '.join(made)} for {out:g} g"

    def check(what, v, tier):
        kcal, p, c, f = v[:4]
        atwater = 4 * p + 4 * c + 9 * f
        drink = kcal > atwater and any(w in what.lower() for w in ("beer", "wine", "whisk", "rum", "vodka", "alcohol", "liqueur", "cocktail"))
        bad = []
        if kcal < 0 or kcal > 905: bad.append(f"kcal {kcal:.0f}")
        if p + c + f > 103: bad.append(f"macros {p + c + f:.0f} g in 100 g")
        if not drink and abs(kcal - atwater) > 0.22 * max(kcal, atwater) + 14: bad.append(f"kcal {kcal:.0f} but its macros give {atwater:.0f}")
        if v[7] and v[7] > 2500 and "salt" not in what.lower() and tier == 0 and what not in ("Pickle",): bad.append(f"sodium {v[7]:.0f}")
        return bad

    names = {}
    for n, line in enumerate((HERE / "foods.txt").read_text(encoding="utf-8").splitlines(), 1):
        line = line.strip()
        if not line or line.startswith("#"):
            continue
        if line.startswith("="):
            who, what = line[1:].split("|")
            items = []
            for part in what.split(","):
                fid, qty, unit = part.split()
                if fid not in done: problems.append(f"line {n}: no food {fid}")
                items.append([fid, float(qty), unit])
            combos.append({"a": [a.strip() for a in who.split(",")], "i": items})
            continue
        fid, name, also, src, units = [x.strip() for x in line.split("|")]
        per, where, made = source(fid, src)
        problems += [f"{name}: {b}" for b in check(name, per, 0)]
        done[fid] = per
        food = {"id": fid, "n": name, "a": [a.strip() for a in also.split(",") if a.strip()], "s": where, "v": [None if x is None else round(x, 3) for x in per], "u": []}
        if made: food["m"] = made
        for u in units.split(","):
            u = u.strip()
            if u.startswith("dry:"):
                food["dry"] = u[4:]
                continue
            unit, grams = u.rsplit(" ", 1)
            food["u"].append([unit, float(grams)])
        for a in [name, *food["a"]]:
            k = a.lower()
            if k in names and names[k] != fid: problems.append(f"line {n}: '{a}' is already {names[k]}")
            names[k] = fid
        foods.append(food)
    everyday = len(foods)

    # --- the long tail, for searching: INDB dishes whose numbers can be right
    left_out = 0
    for code, r in indb.items():
        v, name = from_indb(code), re.sub(r"\s+", " ", r["food_name"]).strip()
        grams = float(r["unit_serving_energy_kcal"] or 0) / max(float(r["energy_kcal"] or 1), 1) * 100
        # Its fried dishes count all the oil in the pan, and its boiled ones the water: fat above 40 % outside sweets, or a boiled egg of 45 kcal
        if check(name, v, 1) or v[3] > 40 or (v[0] > 480) or (v[7] or 0) > 1500 or "oiled egg" in name or not 10 <= grams <= 450:
            left_out += 1
            continue
        also = [a.strip() for part in re.findall(r"\((.*)\)", name) for a in re.split(r"[/,;()]", part) if len(a.strip()) > 3 and (" " in a.strip() or a.strip().lower() not in COMMON)]
        plain = re.sub(r"\s*\(.*", "", name)
        unit = {"bowl": "bowl", "plate": "plate", "glass": "glass", "tall glass": "glass", "cup": "cup", "tea cup": "cup", "tablespoon": "tbsp", "slice": "slice"}.get(r["servings_unit"], "piece" if grams < 200 else "serving")
        foods.append({"id": "i-" + code.lower(), "n": plain, "a": also, "s": "Indian Nutrient Databank, " + name, "v": [None if x is None else round(x, 3) for x in v], "u": [[unit, round(grams)]], "t": 1})
    indian = len(foods) - everyday

    portions = {}
    for r in rows(fdir / "food_portion.csv"):
        portions.setdefault(r["fdc_id"], []).append((r["portion_description"], float(r["gram_weight"] or 0)))
    for i, name in fn_names.items():
        v = fn[i]
        if re.search(r"\b(baby|infant|human|toddler|as ingredient|NS as to|formula)\b", name, re.I) or v[0] is None or check(name, v, 2):
            continue
        units = []
        for what, grams in portions.get(i, []):
            w = what.lower()
            unit = "serving" if "not specified" in w else "cup" if w.startswith("1 cup") else "tbsp" if w.startswith("1 tablespoon") else "slice" if "slice" in w else "piece" if re.match(r"1 (medium|item|piece|regular|egg|bar|cookie|roll|sandwich|burger)", w) else None
            if unit and grams > 0 and unit not in [u[0] for u in units]:
                units.append([unit, grams])
        units.sort(key=lambda u: u[0] != "serving")
        foods.append({"id": "f-" + i, "n": name.replace(", NFS", ""), "a": [], "s": "USDA, " + name, "v": [None if x is None else round(x, 3) for x in v], "u": units or [["serving", 100]], "t": 2})

    if problems:
        sys.exit("\n".join(problems))
    out = HERE.parent / "internal" / "food" / "foods.json.gz"
    raw = json.dumps({"keys": KEYS, "foods": foods, "combos": combos}, ensure_ascii=False, separators=(",", ":")).encode()
    out.write_bytes(gzip.compress(raw, 9, mtime=0))
    print(f"{everyday} everyday, {indian} Indian dishes ({left_out} left out as implausible), {len(foods) - everyday - indian} from USDA, {len(combos)} combinations: {out.stat().st_size // 1024} KB")
    if "-v" in sys.argv:
        for f in foods[:everyday]:
            u, g = f["u"][0]
            print(f"{f['n'][:26]:26} 1 {u:8} {g:5.0f} g  {f['v'][0] * g / 100:5.0f} kcal  P{f['v'][1] * g / 100:5.1f} C{f['v'][2] * g / 100:5.1f} F{f['v'][3] * g / 100:5.1f}  per100 {f['v'][0]:.0f}")


main(Path(sys.argv[1]))
