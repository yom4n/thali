package parse

import "strings"

func set(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(s) {
		m[w] = true
	}
	return m
}

var numbers = map[string]float64{
	"a": 1, "an": 1, "one": 1, "two": 2, "three": 3, "four": 4, "five": 5, "six": 6, "seven": 7, "eight": 8, "nine": 9, "ten": 10, "eleven": 11, "twelve": 12, "dozen": 12,
	"couple": 2, "few": 3, "single": 1, "double": 2, "half": 0.5, "quarter": 0.25,
	"ek": 1, "do": 2, "teen": 3, "tin": 3, "char": 4, "chaar": 4, "paanch": 5, "panch": 5, "chhe": 6, "che": 6, "chah": 6, "saat": 7, "aath": 8, "nau": 9, "das": 10, "dus": 10, "baarah": 12, "barah": 12,
	"aadha": 0.5, "aadhi": 0.5, "aadhe": 0.5, "adha": 0.5, "adhi": 0.5, "adhe": 0.5, "dedh": 1.5, "derh": 1.5, "dhai": 2.5, "dhaai": 2.5, "pauna": 0.75, "sava": 1.25, "sawa": 1.25,
	"thoda": 0.5, "thodi": 0.5, "thode": 0.5, "thora": 0.5, "little": 0.5,
}

var units = map[string]string{}

func init() {
	for unit, said := range map[string]string{
		"g": "g gm gms gram grams gramme gr", "ml": "ml mls millilitre milliliter", "kg": "kg kgs kilo kilos", "l": "l litre liter litres liters ltr", "oz": "oz ounce ounces",
		"katori": "katori katoris katoriyan katora katoree vati", "bowl": "bowl bowls bowlful", "plate": "plate plates thali plateful", "cup": "cup cups", "mug": "mug mugs", "glass": "glass glasses gilas gilaas glas",
		"kulhad": "kulhad kullhad", "tbsp": "tbsp tablespoon tablespoons tbs", "tsp": "tsp teaspoon teaspoons", "spoon": "spoon spoons spoonful chammach chamach chamcha chammachh", "ladle": "ladle ladles karchi",
		"handful": "handful handfuls mutthi muthi", "piece": "piece pieces pc pcs pcs nos tukda tukde", "slice": "slice slices", "scoop": "scoop scoops", "packet": "packet packets pack packs pkt pouch sachet",
		"can": "can cans tin", "bottle": "bottle bottles", "peg": "peg pegs", "shot": "shot shots", "pint": "pint pints", "serving": "serving servings portion portions helping", "cube": "cube cubes", "bar": "bar bars",
		"tub": "tub tubs", "bucket": "bucket buckets", "square": "square squares",
	} {
		for _, s := range strings.Fields(said) {
			units[s] = unit
		}
	}
	delete(units, "tin") // three, in Hindi
}

var sizes = map[string]string{"small": "small", "chota": "small", "chhota": "small", "choti": "small", "chhoti": "small", "chote": "small", "medium": "medium", "regular": "medium", "large": "large", "big": "large", "bada": "large", "badi": "large", "bade": "large", "huge": "large"}
var bigger = map[string]float64{"small": 0.75, "medium": 1, "large": 1.35}

// Which meal a word means.
var meals = map[string]string{
	"breakfast": "breakfast", "brekkie": "breakfast", "brekky": "breakfast", "brkfast": "breakfast", "bfast": "breakfast", "nashta": "breakfast", "nashte": "breakfast", "naashta": "breakfast", "naashte": "breakfast", "morning": "breakfast", "subah": "breakfast", "subha": "breakfast",
	"lunch": "lunch", "brunch": "lunch", "dopahar": "lunch", "dopaher": "lunch", "dophar": "lunch", "afternoon": "lunch",
	"snack": "snacks", "snacks": "snacks", "evening": "snacks", "shaam": "snacks", "sham": "snacks", "munching": "snacks",
	"dinner": "dinner", "supper": "dinner", "night": "dinner", "tonight": "dinner", "raat": "dinner", "rat": "dinner",
}

// Words that carry nothing about the food.
var filler = set(`i me my mine we had have having has ate eat eaten eating drank drink drunk took taken take got just now abhi today aaj was is it the this that these those of ka ki ke ko k se mai main mein maine mene mene hai tha thi the hain
 khaya khaye khayi khai khaa kha khaana khana khali khaliya piya pi pee li liya liye lia lelia kiya kar karke tha ab so very really yummy tasty good nice great delicious amazing yaar bhai bro lol haha please pls log add
 homemade home made ghar office mom moms mummy maa papa mess canteen restaurant cooked fresh garam hot warm cold thanda thandi thande plain simple normal sada wala wali wale vala vali waali extra bit sa si some thode
 around about approx approximately almost only bas sirf total also bhi too both each worth used using leftover leftovers left full pura poora puri_ time ke_ for to skipped skip fasted fast nothing kuch nahi nhi from on as during
 x no_ nos_ first later baad mid post pre workout gym after before evening_ quick chilled tadka_ desi more aur_ do_ mixed_ freshly baked grilled_ roasted_ boiled_ steamed_ fried_ serving_ size sized piping spicy masaledar teekha crispy soft thick thin ok okay hmm umm hey
 grilled roasted boiled steamed baked sauteed toasted chopped sliced cut mashed organic healthy light heavy usual regular_ standard medium_ whole entire complete
 stall shop outside inside friend friends friendss party wedding shaadi function hotel dhaba street corner place near train flight airport station cafe cafeteria hostel gharwala college school market
 zomato swiggy blinkit zepto delivery ordered order online parcel birthday celebration colleague colleagues team treat wife husband sister brother dad father mother aunty uncle bhabhi didi nani dadi neighbour guest relatives
 thing things stuff makes make making made cooks cooked cooking bought brought gave given found shared share finished finish started start tried try wanted want needed felt feel feeling hungry full_ craving
 again another other more_ much many lot lots enough quite pretty kind sort type like alike same different new old first_ second third last_ next every each_ all any no_one someone everyone
 because since while when where what which who why how there here then_ than thats its his her their our your you he she they we_ us them him
 am are be been being will would could should can_ cant may might must did does done dont didnt wasnt isnt not_ yes yeah yep nope maybe think guess know knew see saw go going went come came back up down out off over under early late sooner
 weather room raha rahi rahe phone movie
 kaafi bahut bohot zyada jyada kam thik theek acha accha badhiya mast ekdum bilkul phirse dobara wahi yahi vahi aisa waisa jaisa kisi koi sab sabne hum humne tum tumne usne isne uske iske apna apne apni saare sara`)

// Words that only hold others together, also in the name of a product.
var glue = set("ka ki ke ko k se wala wali wale vala vali waali the of my a an some")

// Words that stand between two foods.
var between = set(`and n aur or with w sath saath in plus then phir fir along together ,`)
var without = set("no without bina minus except not")
