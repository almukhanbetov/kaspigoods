package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/jackc/pgx/v5/pgxpool"

	"kaspigoods/internal/classifier"
	"kaspigoods/internal/config"
	"kaspigoods/internal/handler"
	"kaspigoods/internal/translate"
)

const attributesUsage = `usage:
  importer attributes import --source CODE [--category-source CODE] [--create-source --source-name NAME [--demo]]
                             [--format json|csv|xlsx] [--locale ru] [--sheet S] [--full] [--dry-run] [--strict]
                             [--match] [--adopt] [--bind] [--options-policy closed|recommended|open] FILE...
  importer attributes match  --source CODE [--min-similarity 0.5] [--include-demo]
  importer attributes adopt  --source CODE [--options-policy closed]
  importer attributes bind   --source CODE                       sync category bindings (status proposed)
  importer attributes mappings [--status proposed|confirmed|rejected|all] [--source CODE] [--limit 50]
  importer attributes confirm MAPPING_ID | reject MAPPING_ID [--reason TEXT]
  importer attributes map EXTERNAL_ATTRIBUTE_ID ATTRIBUTE_ID     manual mapping (confirmed)
  importer attributes external [--source CODE] [--state unmapped|proposed|mapped|absent]
  importer attributes status ATTRIBUTE_ID confirmed|deprecated|proposed
  importer attributes confirm-bindings CATEGORY_ID [--subtree] [--attribute ID] [--with-attributes]
  importer attributes list [--q TEXT] [--class confirmed,imported,demo] [--source CODE]
  importer attributes card CATEGORY_REF [--lang ru]               effective attributes by group`

const synonymsUsage = `usage:
  importer synonyms import [--source kaspigoods_core] FILE.csv   columns: entity,ref,locale,term[,kind,translation_method,translation_provider]
  importer synonyms export --entity category|attribute|option [--locale kk] [--source CODE] > file.csv
  importer synonyms add --entity category --ref CODE --locale ru --term TEXT [--kind synonym] [--approved]
  importer synonyms list --entity category [--ref CODE] [--locale kk] [--review unreviewed]
  importer synonyms review ENTITY ID approve|reject|edit [--term TEXT]`

func attributesCmd(ctx context.Context, pool *pgxpool.Pool, args []string) error {
	if len(args) == 0 {
		fmt.Println(attributesUsage)
		return errors.New("subcommand required")
	}
	st := &classifier.Store{Pool: pool}
	fs := flag.NewFlagSet("attributes "+args[0], flag.ContinueOnError)
	idArg := func(i int) (int64, error) {
		if len(args) <= i {
			return 0, errors.New("id argument required")
		}
		return strconv.ParseInt(args[i], 10, 64)
	}
	switch args[0] {
	case "import":
		source := fs.String("source", "", "attribute data source code")
		catSource := fs.String("category-source", "", "data source of the categories in bindings (default: from file or --source)")
		create := fs.Bool("create-source", false, "create a file_import source if missing")
		sourceName := fs.String("source-name", "", "name of the created source")
		demo := fs.Bool("demo", false, "created source is demo data")
		license := fs.String("license-notes", "", "licence notes of the created source")
		format := fs.String("format", "", "json|csv|xlsx (default: from file name)")
		locale := fs.String("locale", "ru", "locale of unlabelled name columns")
		sheet := fs.String("sheet", "", "XLSX sheet")
		full := fs.Bool("full", false, "input is the complete attribute list: mark missing ones absent")
		dry := fs.Bool("dry-run", false, "validate and preview, roll back")
		strict := fs.Bool("strict", false, "abort on any error")
		match := fs.Bool("match", false, "match with existing attributes")
		adopt := fs.Bool("adopt", false, "create attributes (status proposed) for unmatched ones")
		bind := fs.Bool("bind", false, "sync category bindings (implied by --adopt)")
		policy := fs.String("options-policy", "", "options policy of adopted reference attributes")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *source == "" || fs.NArg() == 0 {
			fmt.Println(attributesUsage)
			return errors.New("--source and at least one FILE are required")
		}
		if *create {
			if _, err := st.EnsureFileSource(ctx, *source, *sourceName, *demo, *license); err != nil {
				return err
			}
		}
		f := classifier.Format(*format)
		var err error
		if f == "" {
			if f, err = classifier.DetectFormat(fs.Arg(0)); err != nil {
				return err
			}
		}
		var files []classifier.InputFile
		for _, p := range fs.Args() {
			fh, err := os.Open(p)
			if err != nil {
				return err
			}
			defer fh.Close()
			files = append(files, classifier.InputFile{Name: p, R: fh})
		}
		set, issues, err := classifier.ParseAttributeFiles(f, files, classifier.ParseOptions{DefaultLocale: *locale, Sheet: *sheet})
		if err != nil {
			return err
		}
		res, err := st.ImportAttributes(ctx, set, issues, classifier.AttrImportOptions{Source: *source, CategorySource: *catSource,
			JobType: handler.JobType(f), InputRef: strings.Join(fs.Args(), ","), Actor: cliActor().ID, Full: *full, DryRun: *dry,
			Strict: *strict, Match: *match, Adopt: *adopt, Bind: *bind, OptionsPolicy: *policy})
		printIssues(res.Issues, 20)
		_ = printJSON(res)
		return err
	case "match":
		source := fs.String("source", "", "data source code")
		sim := fs.Float64("min-similarity", 0.5, "pg_trgm similarity threshold")
		demo := fs.Bool("include-demo", false, "also propose demo attributes")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		n, err := st.MatchAttributes(ctx, *source, *sim, *demo)
		if err != nil {
			return err
		}
		fmt.Printf("attribute proposals created or updated: %d\n", n)
		return nil
	case "adopt":
		source := fs.String("source", "", "data source code")
		policy := fs.String("options-policy", "", "closed|recommended|open")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		res, issues, err := st.AdoptAttributes(ctx, *source, classifier.AttrAdoptOptions{OptionsPolicy: *policy, Actor: cliActor().ID})
		printIssues(issues, 20)
		_ = printJSON(res)
		return err
	case "bind":
		source := fs.String("source", "", "data source code")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		res, issues, err := st.SyncBindings(ctx, *source, cliActor().ID)
		printIssues(issues, 20)
		_ = printJSON(res)
		return err
	case "mappings":
		status := fs.String("status", "proposed", "proposed|confirmed|rejected|all")
		source := fs.String("source", "", "data source code")
		limit := fs.Int("limit", 50, "rows")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *status == "all" {
			*status = ""
		}
		items, total, err := st.AttributeMappings(ctx, classifier.AttrMappingQuery{Status: *status, Source: *source, Limit: *limit})
		if err != nil {
			return err
		}
		w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(w, "ID\tSOURCE\tEXTERNAL\tTYPE\tMETHOD\tCONF\tATTRIBUTE")
		for _, m := range items {
			fmt.Fprintf(w, "%d\t%s\t%s %s\t%s\t%s\t%.2f\t%s (%s, %s)\n", m.ID, m.Source, m.ExternalCode, string(m.ExternalNames),
				m.ExternalType, m.Method, derefF(m.Confidence), m.AttributeCode, m.AttributeName, m.AttributeType)
		}
		_ = w.Flush()
		fmt.Printf("total: %d\n", total)
		return nil
	case "confirm", "reject":
		id, err := idArg(1)
		if err != nil {
			return err
		}
		reason := fs.String("reason", "", "reject reason")
		if err := fs.Parse(args[2:]); err != nil {
			return err
		}
		var d classifier.AttrMappingDecision
		if args[0] == "confirm" {
			d, err = st.ConfirmAttributeMapping(ctx, id, cliActor())
		} else {
			d, err = st.RejectAttributeMapping(ctx, id, *reason, cliActor())
		}
		if err != nil {
			return err
		}
		return printJSON(d)
	case "map":
		ext, err := idArg(1)
		if err != nil {
			return err
		}
		attr, err := idArg(2)
		if err != nil {
			return err
		}
		d, err := st.MapAttribute(ctx, ext, attr, cliActor())
		if err != nil {
			return err
		}
		return printJSON(d)
	case "external":
		source := fs.String("source", "", "data source code")
		state := fs.String("state", "", "unmapped|proposed|mapped|absent")
		limit := fs.Int("limit", 50, "rows")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		items, total, err := st.ExternalAttributes(ctx, *source, *state, *limit, 0)
		if err != nil {
			return err
		}
		w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(w, "ID\tSOURCE\tCODE\tNAMES\tTYPE\tUNIT\tSTATE\tVALUES\tCATEGORIES")
		for _, e := range items {
			fmt.Fprintf(w, "%d\t%s\t%s\t%s\t%s\t%s\t%s\t%d/%d\t%d\n", e.ID, e.Source, e.Code, string(e.Names), e.DataType,
				deref(e.Unit), e.State, e.ValuesMapped, e.Values, e.Categories)
		}
		_ = w.Flush()
		fmt.Printf("total: %d\n", total)
		return nil
	case "status":
		id, err := idArg(1)
		if err != nil {
			return err
		}
		if len(args) < 3 {
			return errors.New("status required: confirmed|deprecated|proposed")
		}
		if err := st.SetAttributeStatus(ctx, id, args[2], cliActor()); err != nil {
			return err
		}
		fmt.Printf("attribute %d: %s\n", id, args[2])
		return nil
	case "confirm-bindings":
		id, err := idArg(1)
		if err != nil {
			return err
		}
		sub := fs.Bool("subtree", false, "also the subtree")
		attr := fs.Int64("attribute", 0, "only this attribute id")
		withAttrs := fs.Bool("with-attributes", false, "also confirm the bound attributes")
		if err := fs.Parse(args[2:]); err != nil {
			return err
		}
		nb, na, err := st.ConfirmBindings(ctx, id, *sub, *attr, *withAttrs, cliActor())
		if err != nil {
			return err
		}
		fmt.Printf("bindings confirmed: %d, attributes confirmed: %d\n", nb, na)
		return nil
	case "list":
		q := fs.String("q", "", "search")
		class := fs.String("class", "", "data classes")
		source := fs.String("source", "", "data source")
		limit := fs.Int("limit", 50, "rows")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		var cl []string
		if *class != "" {
			cl = strings.Split(*class, ",")
		}
		items, total, err := st.ListAttributes(ctx, classifier.AttributeQuery{Q: *q, Classes: cl, Source: *source, Limit: *limit})
		if err != nil {
			return err
		}
		w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(w, "ID\tCODE\tNAME\tTYPE\tUNIT\tSTATUS\tCLASS\tSOURCE\tCATEGORIES")
		for _, a := range items {
			fmt.Fprintf(w, "%d\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%d\n", a.ID, a.Code, a.Name, a.DataType, deref(a.Unit), a.Status,
				a.DataClass, a.Source, a.Categories)
		}
		_ = w.Flush()
		fmt.Printf("total: %d\n", total)
		return nil
	case "card":
		if len(args) < 2 {
			return errors.New("CATEGORY_REF required")
		}
		lang := fs.String("lang", "ru", "locale")
		if err := fs.Parse(args[2:]); err != nil {
			return err
		}
		id, err := st.ResolveCategory(ctx, args[1])
		if err != nil {
			return err
		}
		v, err := st.CategoryAttributes(ctx, id, classifier.CategoryAttributesQuery{Locale: *lang})
		if err != nil {
			return err
		}
		for _, g := range v.Groups {
			fmt.Printf("== %s (%s)\n", g.Name, g.Code)
			for _, list := range [][]classifier.CategoryAttribute{g.Required, g.Optional} {
				for _, a := range list {
					flag := "optional"
					if a.Required {
						flag = "REQUIRED"
					}
					inh := ""
					if a.Inherited {
						inh = " ← " + a.DefinedInCode
					}
					fmt.Printf("  %-8s %-40s %-10s %-6s [%s, %s]%s\n", flag, a.Name, a.DataType, deref(a.Unit), a.BindingStatus, a.DataClass, inh)
				}
			}
		}
		fmt.Printf("total: %d, required: %d\n", v.Total, v.Required)
		return nil
	}
	fmt.Println(attributesUsage)
	return fmt.Errorf("unknown attributes command %q", args[0])
}

func synonymsCmd(ctx context.Context, pool *pgxpool.Pool, args []string) error {
	if len(args) == 0 {
		fmt.Println(synonymsUsage)
		return errors.New("subcommand required")
	}
	st := &classifier.Store{Pool: pool}
	fs := flag.NewFlagSet("synonyms "+args[0], flag.ContinueOnError)
	switch args[0] {
	case "import":
		source := fs.String("source", "kaspigoods_core", "data source of the synonyms")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if fs.NArg() == 0 {
			return errors.New("FILE.csv required")
		}
		f, err := os.Open(fs.Arg(0))
		if err != nil {
			return err
		}
		defer f.Close()
		res, err := st.ImportSynonyms(ctx, f, *source, cliActor())
		if err != nil {
			return err
		}
		return printJSON(res)
	case "export":
		entity := fs.String("entity", "category", "category|attribute|option")
		locale := fs.String("locale", "", "locale")
		source := fs.String("source", "", "data source")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		n, err := st.ExportSynonyms(ctx, os.Stdout, *entity, *locale, *source)
		fmt.Fprintf(os.Stderr, "exported: %d\n", n)
		return err
	case "add":
		in := classifier.SynonymInput{}
		fs.StringVar(&in.Entity, "entity", "category", "category|attribute|option")
		fs.StringVar(&in.Ref, "ref", "", "entity code or id (option: <attribute>|<option>)")
		fs.StringVar(&in.Locale, "locale", "ru", "ru|kk|en")
		fs.StringVar(&in.Term, "term", "", "synonym")
		fs.StringVar(&in.Kind, "kind", "synonym", strings.Join(classifier.SynonymKinds, "|"))
		fs.StringVar(&in.Method, "method", "manual", "manual|machine")
		fs.StringVar(&in.Provider, "provider", "", "provider of machine synonyms")
		fs.StringVar(&in.Source, "source", "kaspigoods_core", "data source")
		fs.BoolVar(&in.Approved, "approved", false, "the operator approves the entry")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		s, err := st.AddSynonym(ctx, in, cliActor())
		if err != nil {
			return err
		}
		return printJSON(s)
	case "list":
		entity := fs.String("entity", "category", "category|attribute|option")
		ref := fs.String("ref", "", "entity reference")
		locale := fs.String("locale", "", "locale")
		review := fs.String("review", "", "unreviewed|approved|rejected")
		limit := fs.Int("limit", 100, "rows")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		var id int64
		if *ref != "" {
			var err error
			if id, err = st.ResolveSynonymEntity(ctx, *entity, *ref); err != nil {
				return err
			}
		}
		items, total, err := st.ListSynonyms(ctx, classifier.SynonymQuery{Entity: *entity, EntityID: id, Locale: *locale, Review: *review, Limit: *limit})
		if err != nil {
			return err
		}
		w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(w, "ID\tREF\tLOCALE\tTERM\tKIND\tMETHOD\tREVIEW\tSOURCE")
		for _, s := range items {
			fmt.Fprintf(w, "%d\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", s.ID, s.Ref, s.Locale, s.Term, s.Kind, s.Method, s.Review, s.Source)
		}
		_ = w.Flush()
		fmt.Printf("total: %d\n", total)
		return nil
	case "review":
		if len(args) < 4 {
			return errors.New("usage: synonyms review ENTITY ID approve|reject|edit [--term TEXT]")
		}
		id, err := strconv.ParseInt(args[2], 10, 64)
		if err != nil {
			return err
		}
		term := fs.String("term", "", "new term (edit)")
		if err := fs.Parse(args[4:]); err != nil {
			return err
		}
		if err := st.ReviewSynonym(ctx, args[1], id, args[3], *term, cliActor()); err != nil {
			return err
		}
		fmt.Println("ok")
		return nil
	}
	fmt.Println(synonymsUsage)
	return fmt.Errorf("unknown synonyms command %q", args[0])
}

// translationsExtra handles machine translation and review (translations machine|queue|review).
func translationsExtra(ctx context.Context, pool *pgxpool.Pool, cfg config.Translate, args []string) (bool, error) {
	st := &classifier.Store{Pool: pool}
	fs := flag.NewFlagSet("translations "+args[0], flag.ContinueOnError)
	switch args[0] {
	case "machine":
		entities := fs.String("entities", "", "comma list of category,attribute,option,group (default: all)")
		from := fs.String("from", "ru", "source locale")
		to := fs.String("to", "kk", "target locale")
		root := fs.Int64("root", 0, "categories: only this subtree (id)")
		source := fs.String("source", "", "only entities of this data source")
		limit := fs.Int("limit", 1000, "max items per entity")
		dry := fs.Bool("dry-run", false, "only count what would be translated (no provider needed)")
		if err := fs.Parse(args[1:]); err != nil {
			return true, err
		}
		var p translate.Provider
		if !*dry {
			var err error
			if p, err = translate.FromEnv(cfg.Provider, cfg.APIKey, cfg.BaseURL); err != nil {
				return true, err
			}
		}
		var list []string
		if *entities != "" {
			list = strings.Split(*entities, ",")
		}
		res, err := st.MachineTranslate(ctx, p, classifier.MTOptions{Entities: list, From: *from, To: *to, RootID: *root,
			Source: *source, Limit: *limit, DryRun: *dry, Actor: cliActor().ID})
		_ = printJSON(res)
		return true, err
	case "queue":
		entity := fs.String("entity", "category", "category|attribute|option|group")
		locale := fs.String("locale", "kk", "locale")
		method := fs.String("method", "machine", "machine|manual|source|any")
		review := fs.String("review", "unreviewed", "unreviewed|approved|rejected|any")
		limit := fs.Int("limit", 50, "rows")
		if err := fs.Parse(args[1:]); err != nil {
			return true, err
		}
		items, total, err := st.Translations(ctx, classifier.TranslationQuery{Entity: *entity, Locale: *locale, Method: *method, Review: *review, Limit: *limit})
		if err != nil {
			return true, err
		}
		w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(w, "ID\tREF\tLOCALE\tSOURCE TEXT\tTRANSLATION\tMETHOD\tREVIEW")
		for _, t := range items {
			fmt.Fprintf(w, "%d\t%s\t%s\t%s\t%s\t%s\t%s\n", t.EntityID, t.Ref, t.Locale, deref(t.SourceText), t.Name, t.Method, t.Review)
		}
		_ = w.Flush()
		fmt.Printf("total: %d\n", total)
		return true, nil
	case "review":
		if len(args) < 5 {
			return true, errors.New("usage: translations review ENTITY ID LOCALE approve|reject|edit [--name TEXT]")
		}
		id, err := strconv.ParseInt(args[2], 10, 64)
		if err != nil {
			return true, err
		}
		name := fs.String("name", "", "corrected translation (edit)")
		if err := fs.Parse(args[5:]); err != nil {
			return true, err
		}
		if err := st.ReviewTranslation(ctx, args[1], id, args[3], args[4], *name, cliActor()); err != nil {
			return true, err
		}
		fmt.Println("ok")
		return true, nil
	}
	return false, nil
}
