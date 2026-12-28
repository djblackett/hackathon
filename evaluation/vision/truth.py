"""Dataset labels expressed as vocabulary concepts.

truth(row) gives (yes, no): concepts people confirmed and concepts they ruled
out, each with every broader or narrower concept that follows. All others are
unknown, and a prediction of an unknown concept is counted as such, not as wrong.
"""

import json
from functools import cache
from pathlib import Path

VOCABULARY = json.loads((Path(__file__).resolve().parents[2] / "internal/vision/vocabulary.json").read_text())
CONCEPTS = {c["id"]: c for c in VOCABULARY["concepts"]}


def pairs(text):
    out = {}
    for item in text.replace("\n", ";").split(";"):
        if item.strip():
            names, _, ids = item.partition("=")
            for n in names.split(","):
                out[n.strip()] = ids.split()
    return out


# COCO marks every instance of its 80 classes, so an absent class is a "no".
COCO = pairs("""person=people;bicycle=bicycle;car=car;motorcycle=motorcycle;airplane=airplane;bus=bus;train=train;truck=truck;boat=boat;traffic light=traffic-light
fire hydrant,parking meter,frisbee,sports ball,backpack,potted plant,hair drier,toothbrush,baseball glove,snowboard,skis,surfboard,skateboard=;stop sign=sign;bench=bench;bird=bird;cat=cat;dog=dog
horse=horse;sheep=sheep;cow=cow;elephant=elephant;bear=bear;zebra=zebra;giraffe=giraffe;umbrella=umbrella;handbag=handbag;tie=;suitcase=suitcase;kite=kite;baseball bat=baseball
tennis racket=tennis;bottle=bottle;wine glass=;cup,bowl=crockery;fork,knife,spoon=cutlery;banana=banana;apple=apple;sandwich=sandwich;orange=orange-fruit;broccoli=broccoli;carrot=carrot
hot dog=hot-dog;pizza=pizza;donut=pastry;cake=cake;chair=chair;couch=sofa;bed=bed;dining table=table-furniture;toilet=toilet;tv=;laptop=laptop;mouse=;remote=remote;keyboard=keyboard
cell phone=phone;microwave=;oven=oven;toaster=;sink=sink;refrigerator=refrigerator;book=book;clock=clock;vase=vase;scissors=scissors;teddy bear=teddy-bear""")

OPEN = pairs("""Person,People,Human=people;Mammal,Animal,Fauna,Wildlife=animal;Building=;Tree=tree;Plant,Flora=plant;Car=car;Vehicle,Land vehicle,Mode of transport=vehicle;Food,Dish,Cuisine,Meal=food
Sports,Individual sport,Team sport=sport;Animal=animal;Footwear,Shoe=shoes;Flower,Wildflower=flower;Sea,Ocean=coast;Guitar=string-instrument;String instrument,Chordophone=string-instrument
Fruit=fruit;Illustration=illustration;Boat,Watercraft=boat;Dress,Gown=dress;Road=road;Text=;Chair=chair;Musical instrument=music;Drawing,Sketch=drawing;Dog=dog;Bird=bird;Ship=ship;Toy=toy;Book=book
Bed=bed;Vegetable=vegetables;Mountain,Mountain range=mountain;Landscape=;Snow=snow;Cartoon=illustration;Fixed-wing aircraft,Airplane,Airliner=airplane;Microphone=microphone;Shelf,Bookcase=shelf
Insect=insect;City,Metropolitan area,Cityscape=urban;Acoustic guitar=acoustic-guitar;Electric guitar,Bass guitar=electric-guitar;Wind instrument=wind-instrument;Sports car=sports-car;Poster=poster
Electronics,Electronic device=electronics;Couch,Studio couch=sofa;Laptop=laptop;Computer keyboard=keyboard;Bicycle=bicycle;Truck=truck;Fish=fish;Antique car,Vintage car,Classic car=vintage-car
Street=street;Screenshot=screen;Cake=cake;Crowd=crowd;River,Stream,Watercourse=river;Map=map;Piano=piano;Library=library;Bread=bread;Salad=salad;Lake,Loch,Crater lake=lake;Horse=horse
Television=television;Bus=bus;Forest,Woodland,Jungle=forest;Motorcycle=motorcycle;Castle=castle;Tower=tower;Mobile phone=phone;Clock,Wall clock=clock;Painting=painting;Train=train;Bedroom=bedroom
Coast,Shore=coast;Football,Soccer=football;Sunset,Sunrise=sunset;Camera,Digital camera,Reflex camera=camera;Watch=watch;Ice cream=ice-cream;Violin,Fiddle=violin;Concert,Rock concert=concert
Lamp=lamp;Diagram=diagram;Desert,Erg,Dune=desert;Trumpet=trumpet;Waterfall=waterfall;Wine=wine;Race car=race-car;Computer monitor=computer;Jewellery=jewellery;Skyscraper,Tower block=skyscraper
Beach=beach;Cat=cat;Stadium=stadium;Seafood=seafood;Downtown=urban;Skiing,Cross-country skiing,Nordic skiing=skiing;Musical keyboard=keyboard-instrument;Church,Cathedral=church;Glasses,Sunglasses=glasses
Underwater,Coral reef=underwater;Saxophone=saxophone;Sushi=sushi;Telephone=;Drum,Drums (Music)=drums;Harbor,Port=harbour;Kitchen=kitchen;Wedding=wedding;Cactus=cactus;Classroom=classroom;Pizza=pizza
Fireworks=fireworks;Butterfly=butterfly;Logo=logo;French horn=french-horn;Jet aircraft=aircraft;Alcoholic beverage,Drink=drink;Accordion=accordion;Tennis=tennis;Swimming=swimming;Helicopter=helicopter
Flute=flute;Party=party;Cello,Double bass=cello;Organ (Musical Instrument)=organ;Swimming pool=swimming-pool;Restaurant=restaurant;Stage=stage;Ukulele=ukulele;Bridge (structure)=bridge
Living room=living-room;Trombone=trombone;Spider=spider;Palm tree=palm-tree;Hat=hat;High heels=shoes;Equestrianism,Equestrian sport=horse-riding;Graffiti,Mural=graffiti;Statue,Sculpture=statue
Market=market;House=house;Beer=beer;Coffee,Espresso,Cappuccino=coffee;Hamburger=burger;Cheese=cheese;Egg=egg;Soup=soup;Dessert=;Pastry=pastry;Meat=meat;Tractor=tractor;Penguin=penguin;Owl=owl;Duck=duck
Snake=snake;Lizard=lizard;Turtle=turtle;Frog=frog;Elephant=elephant;Rabbit=rabbit;Monkey=monkey;Deer=deer;Whale,Dolphin=whale;Bee=bee;Beetle=beetle;Mushroom=mushroom;Rose=rose;Sunflower=sunflower;Tulip=tulip
Tram=tram;Sailboat,Yacht,Sailing=sailboat;Canoe,Kayak,Canoeing=canoe;Hot air balloon=hot-air-balloon;Baseball=baseball;Volleyball=volleyball;Golf=golf;Surfing=surfing;Skateboarding=skateboarding
Harp=harp;Synthesizer=synthesizer;Headphones=headphones;Loudspeaker=loudspeaker;Table,Desk=table-furniture;Bottle=bottle;Umbrella=umbrella;Doll=doll;Handbag=handbag;Lighthouse=lighthouse;Mosque=mosque
Ruins=ruins;Cemetery=cemetery;Garden,Park=garden;Greenhouse=greenhouse;Playground=playground;Canyon=canyon;Volcano=volcano;Glacier,Iceberg=glacier;Cave=cave;Field,Meadow,Grassland=field;Farm=farmland
Office=office;Bathroom=bathroom;Dining room=dining-room;Museum=museum;Supermarket=supermarket;Stairs=staircase;Gym=gym;Laboratory=laboratory;Letter=letter;Receipt=receipt;Newspaper=newspaper;Handwriting=handwriting
Pattern=;Performance=;Dance=dance;Fire,Flame=fire;Flag=flag;Traffic light=traffic-light;Toilet=toilet;Sink=sink;Refrigerator=refrigerator;Suitcase=suitcase;Candle=candle;Vase=vase;Curtain=curtain;Mirror=mirror""")

PLACES = pairs("""airfield,runway=airport;airplane_cabin,car_interior,bus_interior,train_interior=vehicle-interior;airport_terminal,subway_station/platform=station-interior;alley=alley;amusement_park,carrousel,water_park=amusement-park
apartment_building/outdoor=apartment;aquarium=;arena/performance,stage/indoor=stage;art_gallery,museum/indoor,natural_history_museum,science_museum=museum;athletic_field/outdoor,football_field,soccer_field,baseball_field=sports-field
basketball_court/indoor,volleyball_court/outdoor=sports-field;attic,basement=attic;auditorium,lecture_room=lecture-hall;auto_factory,assembly_line,oilrig,industrial_area=industrial;badlands,canyon,butte=canyon
bakery/shop=bakery;bamboo_forest=bamboo;bar,pub/indoor,coffee_shop,beer_hall,wet_bar=cafe;barn,farm=;bathroom,shower=bathroom;bazaar/indoor,bazaar/outdoor,market/outdoor,market/indoor=market
beach=beach;bedroom,bedchamber,hotel_room,dorm_room=bedroom;biology_laboratory,chemistry_lab,physics_laboratory=laboratory;boardwalk,pier=pier;bookstore=;botanical_garden,park,yard,picnic_area=garden
formal_garden,topiary_garden=formal-garden;bridge,viaduct,aqueduct,rope_bridge=bridge;canal/urban,canal/natural=canal;castle,palace=castle;catacomb,grotto=cave;cemetery=cemetery;childs_room,nursery,playroom=childs-room
church/indoor=church-interior;church/outdoor=church;classroom,kindergarden_classroom=classroom;cliff=cliff;clothing_store,shoe_shop,gift_shop,jewelry_shop,toyshop,department_store,hardware_store,fabric_store=shop
coast,wave,islet=coast;cockpit=cockpit;conference_room=meeting-room;construction_site=construction;corn_field,field/cultivated,wheat_field,rice_paddy,hayfield=farmland;vineyard,orchard=vineyard
corridor,elevator_lobby=corridor;cottage,house,chalet,mansion=house;creek,river=river;desert/sand,desert/vegetation=desert;dining_room=dining-room;downtown,skyscraper,office_building=;field/wild=field
forest/broadleaf,forest_path=forest;rainforest=rainforest;fountain=fountain;parking_garage/indoor,parking_garage/outdoor,parking_lot=car-park;general_store/indoor,supermarket,pharmacy=supermarket
glacier,iceberg,ice_floe,ice_shelf,crevasse=glacier;greenhouse/indoor,greenhouse/outdoor=greenhouse;gymnasium/indoor,martial_arts_gym=gym;harbor=harbour;highway,desert_road,forest_road,field_road=road
hospital_room,operating_room,veterinarians_office=hospital;kitchen,restaurant_kitchen,galley=kitchen;lagoon,lake/natural=lake;library/indoor=library;lighthouse=lighthouse;living_room,television_room=living-room
lobby,reception,entrance_hall=lobby;marsh,swamp=wetland;mosque/outdoor=mosque;mountain,mountain_path=mountain;mountain_snowy=snowy-mountain;music_studio=recording-studio;ocean=sea;office,home_office,office_cubicles=office
pagoda,temple/asia=temple;pasture=pasture;playground=playground;plaza=town-square;railroad_track,train_station/platform=railway;residential_neighborhood=;restaurant,pizzeria,cafeteria,sushi_bar,fastfood_restaurant,dining_hall=restaurant
ruin,archaelogical_excavation=ruins;server_room=server-room;shopfront=shopfront;ski_slope,ski_resort=ski-slope;sky=sky;snowfield,igloo=snow;stadium/baseball,stadium/football,stadium/soccer=stadium;staircase=staircase
storage_room,loading_dock=warehouse;street,crosswalk=street;swimming_pool/indoor,swimming_pool/outdoor=swimming-pool;tower,water_tower=tower;underwater/ocean_deep=underwater;valley=mountain;village=village;volcano=volcano
waterfall=waterfall;wind_farm,windmill=wind-farm;repair_shop,garage/indoor,auto_showroom=;zen_garden,japanese_garden=garden""".replace("/", "-"))

KIND = pairs("""website=website;app=app;diagram=diagram;chart=chart;letter=letter;form=form;handwritten=handwriting;advertisement=advertisement;news article=newspaper;invoice=invoice;resume=resume;presentation=slide
email,memo,specification,questionnaire,budget,file folder,scientific report=document;scientific publication=article""")


def imagenet():
    """ImageNet's 1000 classes follow a taxonomy, so ranges cover most of them."""
    out = {}

    def put(ids, *spans):
        for s in spans:
            a, b = s if isinstance(s, tuple) else (s, s)
            for i in range(a, b + 1):
                out[i] = [ids]

    put("fish", (0, 6), (389, 397))
    put("chicken", 7, 8)
    put("bird", (9, 21), (80, 96), (127, 146))
    put("bird-of-prey", 21, 22, 23)
    put("owl", 24)
    put("frog", (30, 32))
    put("turtle", (33, 37))
    put("lizard", (38, 48))
    put("snake", (52, 68))
    put("spider", (72, 77))
    put("parrot", 87, 88, 89)
    put("duck", (97, 100))
    put("penguin", 145)
    put("whale", 147, 148)
    put("dog", (151, 268))
    put("fox", (269, 280))
    put("cat", (281, 285))
    put("big-cat", (286, 293))
    put("bear", (294, 297), 387, 388)
    put("beetle", (300, 307))
    put("bee", 309)
    put("insect", 308, (310, 320))
    put("butterfly", (321, 326))
    put("rabbit", (330, 332))
    put("rodent", (333, 338))
    put("horse", 339)
    put("zebra", 340)
    put("pig", 341, 342)
    put("cow", 345, 346, 347)
    put("sheep", 348, 349, 350)
    put("deer", 351, 352, 353)
    put("monkey", (365, 382))
    put("elephant", 385, 386)
    put("accordion", 401)
    put("acoustic-guitar", 402)
    put("airplane", 404)
    put("handbag", 414, 748)
    put("bakery", 415)
    put("banjo", 420)
    put("cello", 486)
    put("bicycle", 444, 671)
    put("shelf", 453)
    put("bottle", 440, 720, 737, 898, 907)
    put("temple", 832)
    put("canoe", 472)
    put("castle", 483, 698)
    put("phone", 487)
    put("drums", 541)
    put("electric-guitar", 546)
    put("fountain", 562)
    put("flute", 558, 683)
    put("french-horn", 566)
    put("trombone", 875)
    put("saxophone", 776)
    put("trumpet", 513)
    put("violin", 889)
    put("harp", 594)
    put("piano", 579, 881)
    put("organ", 687)
    put("keyboard", 508, 878)
    put("laptop", 620, 681)
    put("computer", 527, 664, 782)
    put("television", 851)
    put("telephone", 528, 707)
    put("camera", 732, 759)
    put("microphone", 650)
    put("loudspeaker", 632)
    put("remote", 761)
    put("printer", 742, 713)
    put("clock", 409, 530, 604, 835, 892, 826)
    put("watch", 531)
    put("sofa", 831)
    put("bed", 564, 520)
    put("chair", 423, 559, 765, 857)
    put("table-furniture", 532, 526, 736)
    put("cupboard", 493, 495, 648, 894)
    put("lamp", 619, 846)
    put("vase", 883)
    put("candle", 470)
    put("crockery", 659, 809, 968)
    put("cookware", 505, 567, 909, 521, 544)
    put("umbrella", 879)
    put("toilet", 861)
    put("refrigerator", 760)
    put("oven", 827, 766, 651)
    put("washing-machine", 897)
    put("teddy-bear", 850)
    put("car", 436, 468, 479, 609, 627, 656, 661, 751, 817)
    put("sports-car", 817)
    put("race-car", 751)
    put("vintage-car", 661)
    put("truck", 555, 569, 675, 717, 864, 867)
    put("bus", 654, 779, 874)
    put("train", 466, 547, 565, 820)
    put("tram", 829)
    put("motorcycle", 665, 670)
    put("tractor", 595, 866, 856)
    put("ship", 403, 510, 628, 724, 833, 913)
    put("sailboat", 780, 871, 914, 484)
    put("boat", 554, 576, 625, 814)
    put("hot-air-balloon", 417)
    put("fighter-jet", 895)
    put("shoes", 514, 630, 770, 774, 502, 788)
    put("dress", 578, 689, 601)
    put("hat", 515, 808, 439, 793, 518, 560)
    put("glasses", 836, 837)
    put("jewellery", 679)
    put("mask", 643)
    put("church", 497)
    put("mosque", 668)
    put("lighthouse", 437)
    put("bridge", 821, 839, 888)
    put("library", 624)
    put("pier", 536)
    put("restaurant", 762)
    put("shop", 865)
    put("supermarket", 582)
    put("greenhouse", 580)
    put("food", (924, 969))
    put("ice-cream", 928)
    put("burger", 933)
    put("hot-dog", 934)
    put("bread", 930, 931, 932)
    put("vegetables", (936, 946))
    put("broccoli", 937)
    put("mushroom", 947, (991, 997))
    put("fruit", (948, 957))
    put("apple", 948)
    put("strawberry", 949)
    put("orange-fruit", 950)
    put("banana", 954)
    put("noodles", 959)
    put("meat", 962)
    put("pizza", 963)
    put("wine", 966)
    put("coffee", 967)
    put("cliff", 972)
    put("underwater", 973)
    put("mountain", 970)
    put("lake", 975)
    put("coast", 976, 977, 978)
    put("volcano", 980)
    put("baseball", 981)
    put("wedding", 982)
    put("flower", 985, 986)
    put("website", 916)
    put("book-cover", 921)
    return out


@cache
def above(i):
    out = []
    while i:
        out.append(i)
        i = CONCEPTS[i].get("in")
    return tuple(out)


@cache
def below(i):
    return tuple(c for c in CONCEPTS if i in above(c))


for _m in (COCO, OPEN, PLACES, KIND):
    for _k, _v in _m.items():
        assert all(i in CONCEPTS for i in _v), (_k, _v)
assert all(i in CONCEPTS for v in imagenet().values() for i in v)
NATURE = {"photo"}


def close(yes, no):
    yes = {a for i in yes for a in above(i)}
    return yes, {b for i in no for b in below(i)} - yes


def truth(r):
    g = r.get("source", "").split("/")[1] if r["group"] == "altered" else r["group"]
    if g == "coco":
        seen = {o["name"] for o in r["objects"]}
        # A class shares a concept with others, so all of them must be absent.
        yes = {i for n in seen for i in COCO[n]}
        no = {i for n in COCO if n not in seen for i in COCO[n]} - yes
        return close(yes | NATURE, no)
    if g == "oi":
        yes = {i for n in r["yes"] for i in OPEN.get(n, [])}
        return close(yes, {i for n in r["no"] for i in OPEN.get(n, [])} - yes)
    if g == "places":
        return close(set(PLACES.get(r["scene"], [])) | NATURE, [])
    if g == "imagenet":
        return close(imagenet().get(r["index"], []), [])
    if "kind" in r:
        yes = set(KIND.get(r["kind"], []))
        return close(yes, {i for i, c in CONCEPTS.items() if c["facet"] == "medium" and "in" not in c and i not in {above(y)[-1] for y in yes}} if yes else [])
    return set(), set()


def presumed(r):
    """Concepts that are very likely absent, used for calibration only.

    Verified labels are too sparse to show how often a wrong concept would be
    accepted. Places365 and ImageNet give each picture one main label, and
    documents one kind, so everything unrelated in that facet is presumed wrong.
    """
    yes, _ = truth(r)
    facet = {"places": "scene", "imagenet": "subject"}.get(r["group"], "medium" if "kind" in r else "")
    main = [i for i in yes if CONCEPTS[i]["facet"] == facet]
    if not main:
        return set()
    # People and clothing appear in many pictures of other things.
    common = {"people", "clothing", "table-furniture"} if facet == "subject" else {"garden", "nature", "urban", "indoor"}
    return {i for i, c in CONCEPTS.items() if c["facet"] == facet and above(i)[-1] not in common & {"people", "clothing"} and i not in common
            and i not in yes and not any(y in above(i) for y in main)}


if __name__ == "__main__":
    from collections import Counter

    rows = json.loads((Path(__file__).resolve().parents[2] / ".m3-vision/manifest.json").read_text())
    n = Counter(i for r in rows if r["group"] != "altered" for i in truth(r)[0])
    print(len(n), "of", len(CONCEPTS), "concepts have a confirmed picture;", "none:", [i for i in CONCEPTS if i not in n])
