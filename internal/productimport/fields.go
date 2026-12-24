package productimport

// Field is a target field of the column mapping.
type Field struct {
	Key        string            `json:"key"`
	Labels     map[string]string `json:"labels"`
	Required   bool              `json:"required"`
	Restricted bool              `json:"restricted"` // supplier purchase terms: never stored in raw records, never shown in reports
	aliases    []string
}

func field(key, ru, kk, en string, aliases ...string) Field {
	return Field{Key: key, Labels: map[string]string{"ru": ru, "kk": kk, "en": en}, aliases: append(aliases, ru, kk, en, key)}
}

func required(f Field) Field   { f.Required = true; return f }
func restricted(f Field) Field { f.Restricted = true; return f }

// Fields lists the mapping targets in display order.
var Fields = []Field{
	required(field("uuid", "UUID товара", "Тауар UUID", "Product UUID", "uuid", "external id")),
	field("group", "Группа (путь категории)", "Топ (санат жолы)", "Group (category path)", "группы", "группа", "категория"),
	field("type", "Тип записи", "Жазба түрі", "Record type", "тип"),
	field("code", "Код поставщика", "Жеткізуші коды", "Supplier code", "код", "код товара"),
	required(field("name", "Наименование", "Атауы", "Name", "название", "наименование товара")),
	field("external_code", "Внешний код", "Сыртқы код", "External code"),
	field("article", "Артикул поставщика", "Жеткізуші артикулы", "Supplier article", "артикул"),
	field("unit", "Единица измерения", "Өлшем бірлігі", "Unit", "ед изм"),
	field("price", "Цена продажи", "Сату бағасы", "Sale price", "цена цена продажи", "цена"),
	field("price_currency", "Валюта цены продажи", "Сату бағасының валютасы", "Sale price currency", "валюта цена продажи"),
	restricted(field("purchase_price", "Закупочная цена", "Сатып алу бағасы", "Purchase price")),
	restricted(field("purchase_currency", "Валюта закупочной цены", "Сатып алу бағасының валютасы", "Purchase price currency", "валюта закупочная цена")),
	field("ean13", "Штрихкод EAN13", "EAN13 штрихкоды", "EAN13 barcode", "ean13"),
	field("ean8", "Штрихкод EAN8", "EAN8 штрихкоды", "EAN8 barcode", "ean8"),
	field("code128", "Штрихкод Code128", "Code128 штрихкоды", "Code128 barcode"),
	field("upc", "Штрихкод UPC", "UPC штрихкоды", "UPC barcode"),
	field("gtin", "Штрихкод GTIN", "GTIN штрихкоды", "GTIN barcode", "gtin"),
	field("description", "Описание", "Сипаттамасы", "Description"),
	field("country", "Страна происхождения", "Шығарылған елі", "Country of origin", "страна"),
	field("supplier", "Поставщик", "Жеткізуші", "Supplier"),
	field("vat", "НДС", "ҚҚС", "VAT"),
	field("archived", "Архивный", "Мұрағатталған", "Archived"),
	field("weight", "Вес", "Салмағы", "Weight"),
	field("volume", "Объём", "Көлемі", "Volume"),
	field("image", "Изображение", "Сурет", "Image", "фото"),
	field("tnved", "Код ТН ВЭД", "СЭҚ ТН коды", "HS code (TN VED)", "тн вэд"),
	restricted(field("min_price", "Минимальная цена", "Ең төменгі баға", "Minimum price")),
	restricted(field("min_currency", "Валюта минимальной цены", "Ең төменгі баға валютасы", "Minimum price currency", "валюта минимальная цена")),
}

var fieldByKey, fieldByAlias = func() (map[string]Field, map[string]string) {
	k, a := map[string]Field{}, map[string]string{}
	for _, f := range Fields {
		k[f.Key] = f
		for _, x := range f.aliases {
			a[normHeader(x)] = f.Key
		}
	}
	return k, a
}()

// SuggestMapping maps fields to column indexes by exact (normalized) header names; nothing is guessed by similarity.
func SuggestMapping(headers []string) map[string]int {
	m := map[string]int{}
	for i, h := range headers {
		if key, ok := fieldByAlias[normHeader(h)]; ok {
			if _, dup := m[key]; !dup {
				m[key] = i
			}
		}
	}
	return m
}

type text struct{ ru, kk, en string }

func (t text) in(l string) string {
	switch l {
	case "kk":
		return t.kk
	case "en":
		return t.en
	}
	return t.ru
}

// Issue codes. Warnings go to the manual review queue; error rows are not imported.
const (
	EmptyUUID           = "EMPTY_UUID"
	InvalidUUID         = "INVALID_UUID"
	DuplicateUUID       = "DUPLICATE_UUID"
	DuplicateRow        = "DUPLICATE_ROW"
	NameMissing         = "NAME_MISSING"
	UnsupportedType     = "UNSUPPORTED_TYPE"
	CodeMissing         = "CODE_MISSING"
	ArticleMissing      = "ARTICLE_MISSING"
	UnitMissing         = "UNIT_MISSING"
	UnitUnknown         = "UNIT_UNKNOWN"
	CategoryMissing     = "CATEGORY_MISSING"
	CategoryUnmapped    = "CATEGORY_UNMAPPED"
	PriceMissing        = "PRICE_MISSING"
	PriceInvalid        = "PRICE_INVALID"
	CurrencyMissing     = "CURRENCY_MISSING"
	CurrencyUnknown     = "CURRENCY_UNKNOWN"
	CurrencyForeign     = "CURRENCY_FOREIGN"
	NumberInvalid       = "NUMBER_INVALID"
	CountryUnknown      = "COUNTRY_UNKNOWN"
	FlagUnknown         = "FLAG_UNKNOWN"
	ImageInvalid        = "IMAGE_INVALID"
	BarcodeMissing      = "BARCODE_MISSING"
	BarcodeMultiple     = "BARCODE_MULTIPLE"
	BarcodeInvalid      = "BARCODE_INVALID"
	BarcodeDuplicate    = "BARCODE_DUPLICATE"
	BarcodeTaken        = "BARCODE_TAKEN"
	ArticleDuplicate    = "ARTICLE_DUPLICATE"
	CodeDuplicate       = "CODE_DUPLICATE"
	ExternalCodeDup     = "EXTERNAL_CODE_DUPLICATE"
	EditorConflict      = "EDITOR_CONFLICT"
	SkippedByDuplicates = "SKIPPED_BY_DUPLICATES"
)

var messages = map[string]text{
	EmptyUUID:           {"Нет UUID: запись нельзя идентифицировать", "UUID жоқ: жазбаны анықтау мүмкін емес", "UUID is missing: the record cannot be identified"},
	InvalidUUID:         {"Некорректный UUID", "UUID қате", "Invalid UUID"},
	DuplicateUUID:       {"UUID повторяется в файле с разными данными", "UUID файлда әртүрлі деректермен қайталанады", "UUID is repeated in the file with different data"},
	DuplicateRow:        {"Полный повтор строки, взята первая", "Жол толық қайталанған, біріншісі алынды", "Identical repeated row, the first one is used"},
	NameMissing:         {"Нет наименования", "Атауы жоқ", "Name is missing"},
	UnsupportedType:     {"Тип записи не поддерживается (импортируются только товары)", "Жазба түріне қолдау жоқ (тек тауарлар импортталады)", "Unsupported record type (only products are imported)"},
	CodeMissing:         {"Нет кода поставщика", "Жеткізуші коды жоқ", "Supplier code is missing"},
	ArticleMissing:      {"Нет артикула", "Артикул жоқ", "Article is missing"},
	UnitMissing:         {"Нет единицы измерения", "Өлшем бірлігі жоқ", "Unit is missing"},
	UnitUnknown:         {"Единица измерения не найдена в справочнике", "Өлшем бірлігі анықтамалықта табылмады", "Unit is not in the reference list"},
	CategoryMissing:     {"Нет группы: нужна ручная классификация", "Топ жоқ: қолмен жіктеу қажет", "No group: manual classification required"},
	CategoryUnmapped:    {"Группа не сопоставлена с категорией KASPIGOODS", "Топ KASPIGOODS санатымен сәйкестендірілмеген", "The group is not mapped to a KASPIGOODS category"},
	PriceMissing:        {"Нет цены продажи: предложение приостановлено", "Сату бағасы жоқ: ұсыныс тоқтатылды", "No sale price: the offer is paused"},
	PriceInvalid:        {"Цена не распознана или неоднозначна", "Баға танылмады немесе бірмәнді емес", "The price is not recognised or ambiguous"},
	CurrencyMissing:     {"Нет валюты: цена не записана", "Валюта жоқ: баға жазылмады", "No currency: the price is not stored"},
	CurrencyUnknown:     {"Неизвестная валюта: цена не записана", "Белгісіз валюта: баға жазылмады", "Unknown currency: the price is not stored"},
	CurrencyForeign:     {"Цена не в тенге: сохранена без пересчёта", "Баға теңгемен емес: қайта есептеусіз сақталды", "The price is not in KZT: stored without conversion"},
	NumberInvalid:       {"Число не распознано", "Сан танылмады", "The number is not recognised"},
	CountryUnknown:      {"Страна не найдена в справочнике", "Ел анықтамалықта табылмады", "Country is not in the reference list"},
	FlagUnknown:         {"Непонятный признак архива: товар считается архивным", "Мұрағат белгісі түсініксіз: тауар мұрағатталған деп саналады", "Unclear archive flag: the product is treated as archived"},
	ImageInvalid:        {"Ссылка на изображение некорректна", "Сурет сілтемесі қате", "Invalid image link"},
	BarcodeMissing:      {"Нет ни одного штрихкода", "Бірде-бір штрихкод жоқ", "No barcode"},
	BarcodeMultiple:     {"Несколько штрихкодов в одной ячейке: выберите вручную", "Бір ұяшықта бірнеше штрихкод: қолмен таңдаңыз", "Several barcodes in one cell: choose manually"},
	BarcodeInvalid:      {"Неверный формат или контрольная цифра штрихкода", "Штрихкод пішімі немесе бақылау цифры қате", "Invalid barcode format or check digit"},
	BarcodeDuplicate:    {"Штрихкод указан у нескольких товаров файла", "Штрихкод файлдағы бірнеше тауарда көрсетілген", "The barcode is used by several products of the file"},
	BarcodeTaken:        {"Штрихкод уже принадлежит другому товару каталога", "Штрихкод каталогтағы басқа тауарға тиесілі", "The barcode belongs to another catalog product"},
	ArticleDuplicate:    {"Артикул указан у нескольких товаров", "Артикул бірнеше тауарда көрсетілген", "The article is used by several products"},
	CodeDuplicate:       {"Код поставщика указан у нескольких товаров", "Жеткізуші коды бірнеше тауарда көрсетілген", "The supplier code is used by several products"},
	ExternalCodeDup:     {"Внешний код указан у нескольких товаров", "Сыртқы код бірнеше тауарда көрсетілген", "The external code is used by several products"},
	EditorConflict:      {"Значение изменено редактором: файл его не перезаписал", "Мәнді редактор өзгерткен: файл оны қайта жазбады", "The value was changed by an editor: not overwritten"},
	SkippedByDuplicates: {"Строка пропущена из-за повторов (по настройке импорта)", "Жол қайталануларға байланысты өткізілді (импорт баптауы бойынша)", "The row is skipped because of duplicates (import setting)"},
}

// Message returns the text of an issue code in the language (ru, kk, en), or "" for an unknown code.
func Message(code, lang string) string {
	t, ok := messages[code]
	if !ok {
		return ""
	}
	return t.in(lang)
}
