package domain

// DataType of a dynamic attribute. Must match CHECK on attributes.data_type.
type DataType string

const (
	TypeString    DataType = "string"
	TypeInteger   DataType = "integer"
	TypeDecimal   DataType = "decimal"
	TypeBoolean   DataType = "boolean"
	TypeEnum      DataType = "enum"
	TypeMultiEnum DataType = "multi_enum"
	TypeDate      DataType = "date"
	TypeRange     DataType = "range"
)

// Locales supported by the catalog.
var Locales = []string{"ru", "kk", "en"}

// Catalog rule error codes raised by the database (SQLSTATE 23514, constraint name = code).
const (
	ErrCategoryCycle          = "categories_no_cycle"
	ErrAttrNotInCategory      = "ATTR_NOT_IN_CATEGORY"
	ErrAttrVariantOnProduct   = "ATTR_VARIANT_AXIS_ON_PRODUCT"
	ErrAttrNotVariantAxis     = "ATTR_NOT_VARIANT_AXIS"
	ErrAttrNotMultiple        = "ATTR_NOT_MULTIPLE"
	ErrTooManyValues          = "TOO_MANY_VALUES"
	ErrValueRuleViolation     = "VALUE_RULE_VIOLATION"
	ErrOptionInactive         = "OPTION_INACTIVE"
	ErrOptionNotInCategory    = "OPTION_NOT_IN_CATEGORY"
	ErrProductNotPublishable  = "PRODUCT_NOT_PUBLISHABLE"
	ErrProductCategoryPrimary = "PRODUCT_CATEGORY_IS_PRIMARY"
	ErrStockSellerMismatch    = "STOCK_SELLER_MISMATCH"
	ErrUnitConversionMissing  = "UNIT_CONVERSION_MISSING"
)
