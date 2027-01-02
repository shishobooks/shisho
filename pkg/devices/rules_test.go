package devices

import (
	"context"
	"testing"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/delivery"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func rule(source, delivered string) delivery.Rule {
	return delivery.Rule{SourceFileType: source, DeliveredFileType: delivered}
}

// withoutAudiobooks returns rules without the ones delivering an audiobook.
func withoutAudiobooks(rules []delivery.Rule) []delivery.Rule {
	kept := []delivery.Rule{}
	for _, r := range rules {
		if !models.IsAudiobookFileType(r.DeliveredFileType) {
			kept = append(kept, r)
		}
	}
	return kept
}

// TestService_Rules resolves the Delivery Rules a Device follows, for each
// way a Device can follow them. userDefault is saved as the owner's default
// first (nil leaves it following the built-in rules), and custom is saved as
// the Device's own list when the mode is custom.
func TestService_Rules(t *testing.T) {
	t.Parallel()

	builtIn := delivery.BuiltInRules()
	koboPreset := []delivery.Rule{
		rule(models.FileTypeKePub, models.FileTypeKePub),
		rule(models.FileTypeEPUB, models.FileTypeKePub),
		rule(models.FileTypeCBZ, models.FileTypeKePub),
		rule(models.FileTypeAZW3, models.FileTypeKePub),
		rule(models.FileTypeMOBI, models.FileTypeKePub),
	}
	cases := []struct {
		name        string
		deviceType  string
		mode        string // "" keeps the mode a new Device starts with
		userDefault []delivery.Rule
		custom      []delivery.Rule
		wantMode    string
		want        []delivery.Rule
	}{
		{
			name:       "a new Kobo follows its preset",
			deviceType: DeviceTypeKobo,
			wantMode:   RulesModePreset,
			want:       koboPreset,
		},
		{
			name:       "a new Kindle follows its preset",
			deviceType: DeviceTypeKindle,
			wantMode:   RulesModePreset,
			want: []delivery.Rule{
				rule(models.FileTypeAZW3, models.FileTypeAZW3), rule(models.FileTypeMOBI, models.FileTypeMOBI),
				rule(models.FileTypeEPUB, models.FileTypeAZW3), rule(models.FileTypeKePub, models.FileTypeAZW3),
				rule(models.FileTypeCBZ, models.FileTypeAZW3),
			},
		},
		{
			name:       "a new OPDS app follows the built-in default",
			deviceType: DeviceTypeOPDS,
			wantMode:   RulesModeDefault,
			want:       builtIn,
		},
		{
			name:        "a new Browser follows a customized default",
			deviceType:  DeviceTypeBrowser,
			userDefault: []delivery.Rule{rule(models.FileTypeCBZ, models.FileTypeEPUB), rule(models.FileTypeEPUB, models.FileTypeEPUB)},
			wantMode:    RulesModeDefault,
			want:        []delivery.Rule{rule(models.FileTypeCBZ, models.FileTypeEPUB), rule(models.FileTypeEPUB, models.FileTypeEPUB)},
		},
		{
			name:        "a Kobo following the default drops the rules it can't receive",
			deviceType:  DeviceTypeKobo,
			mode:        RulesModeDefault,
			userDefault: []delivery.Rule{rule(models.FileTypeCBZ, models.FileTypeCBZ), rule(models.FileTypeEPUB, models.FileTypeEPUB), rule(models.FileTypePDF, models.FileTypePDF)},
			wantMode:    RulesModeDefault,
			want:        []delivery.Rule{rule(models.FileTypeEPUB, models.FileTypeEPUB)},
		},
		{
			name:        "a Kindle following a default with no Kindle rule delivers nothing",
			deviceType:  DeviceTypeKindle,
			mode:        RulesModeDefault,
			userDefault: []delivery.Rule{rule(models.FileTypeEPUB, models.FileTypeEPUB)},
			wantMode:    RulesModeDefault,
			want:        []delivery.Rule{},
		},
		{
			name:       "a new CrossPoint follows its preset",
			deviceType: DeviceTypeCrossPoint,
			wantMode:   RulesModePreset,
			want: []delivery.Rule{
				rule(models.FileTypeEPUB, models.FileTypeEPUB), rule(models.FileTypeKePub, models.FileTypeEPUB),
				rule(models.FileTypeAZW3, models.FileTypeEPUB), rule(models.FileTypeMOBI, models.FileTypeEPUB),
			},
		},
		{
			name:        "a CrossPoint following the default keeps only its EPUB rules",
			deviceType:  DeviceTypeCrossPoint,
			mode:        RulesModeDefault,
			userDefault: []delivery.Rule{rule(models.FileTypeCBZ, models.FileTypeCBZ), rule(models.FileTypeEPUB, models.FileTypeEPUB), rule(models.FileTypePDF, models.FileTypePDF)},
			wantMode:    RulesModeDefault,
			want:        []delivery.Rule{rule(models.FileTypeEPUB, models.FileTypeEPUB)},
		},
		{
			name:       "a KOReader following the default drops audiobooks, which it can't play",
			deviceType: DeviceTypeKOReader,
			wantMode:   RulesModeDefault,
			want:       withoutAudiobooks(builtIn),
		},
		{
			name:        "a custom list ignores the default",
			deviceType:  DeviceTypeOPDS,
			mode:        RulesModeCustom,
			userDefault: []delivery.Rule{rule(models.FileTypeEPUB, models.FileTypeEPUB)},
			custom:      []delivery.Rule{rule(models.FileTypeCBZ, models.FileTypeCBZ)},
			wantMode:    RulesModeCustom,
			want:        []delivery.Rule{rule(models.FileTypeCBZ, models.FileTypeCBZ)},
		},
		{
			name:       "a custom list keeps its order",
			deviceType: DeviceTypeKobo,
			mode:       RulesModeCustom,
			custom:     []delivery.Rule{rule(models.FileTypeCBZ, models.FileTypeKePub), rule(models.FileTypeEPUB, models.FileTypeEPUB)},
			wantMode:   RulesModeCustom,
			want:       []delivery.Rule{rule(models.FileTypeCBZ, models.FileTypeKePub), rule(models.FileTypeEPUB, models.FileTypeEPUB)},
		},
		{
			name:       "a Kobo set back to its preset",
			deviceType: DeviceTypeKobo,
			mode:       RulesModePreset,
			wantMode:   RulesModePreset,
			want:       koboPreset,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			db := testdb.New(t)
			service := NewService(db)
			insertTestUser(t, db, 1, "reader")
			ctx := context.Background()

			if tc.userDefault != nil {
				_, err := delivery.NewService(db).SaveUserDefault(ctx, 1, tc.userDefault)
				require.NoError(t, err)
			}
			device, err := service.Create(ctx, 1, "Device", tc.deviceType)
			require.NoError(t, err)
			if tc.mode != "" {
				device, err = service.SetRules(ctx, 1, device.ID, tc.mode, tc.custom)
				require.NoError(t, err)
			}

			device, err = service.Retrieve(ctx, 1, device.ID)
			require.NoError(t, err)
			assert.Equal(t, tc.wantMode, device.DeliveryRulesMode)
			rules, err := service.Rules(ctx, device)
			require.NoError(t, err)
			assert.Equal(t, tc.want, rules)
		})
	}
}

// Under the Kobo preset, a book with a KePub and an EPUB sends the KePub as
// itself, and a book with only an EPUB still gets it as a KePub.
func TestKoboPreset_PrefersKePub(t *testing.T) {
	t.Parallel()
	preset := PresetRules(DeviceTypeKobo)
	book := &models.Book{ID: 1, Files: []*models.File{
		{ID: 1, BookID: 1, FileType: models.FileTypeEPUB, FileRole: models.FileRoleMain},
		{ID: 2, BookID: 1, FileType: models.FileTypeKePub, FileRole: models.FileRoleMain},
	}}

	result := delivery.Resolve(preset, book)
	require.Len(t, result.Ebook, 1)
	assert.Equal(t, 2, result.Ebook[0].File.ID)
	assert.Equal(t, models.FileTypeKePub, result.Ebook[0].DeliveredFileType)
	assert.Empty(t, result.Ebook[0].Chain, "a KePub goes as itself, with no Conversion")

	book.Files = book.Files[:1]
	result = delivery.Resolve(preset, book)
	require.Len(t, result.Ebook, 1)
	assert.Equal(t, 1, result.Ebook[0].File.ID)
	assert.Equal(t, models.FileTypeKePub, result.Ebook[0].DeliveredFileType)
}

// Under the Kobo preset, a Kindle-only book reaches the Kobo as KePub, and a
// book that also has an EPUB sends the EPUB, which needs one Conversion
// instead of two.
func TestKoboPreset_DeliversKindleBooksAsKePub(t *testing.T) {
	t.Parallel()
	preset := PresetRules(DeviceTypeKobo)
	for _, fileType := range []string{models.FileTypeAZW3, models.FileTypeMOBI} {
		book := &models.Book{ID: 1, Files: []*models.File{{ID: 1, BookID: 1, FileType: fileType, FileRole: models.FileRoleMain}}}
		result := delivery.Resolve(preset, book)
		require.Len(t, result.Ebook, 1, fileType)
		assert.Equal(t, models.FileTypeKePub, result.Ebook[0].DeliveredFileType, fileType)

		book.Files = append(book.Files, &models.File{ID: 2, BookID: 1, FileType: models.FileTypeEPUB, FileRole: models.FileRoleMain})
		result = delivery.Resolve(preset, book)
		require.Len(t, result.Ebook, 1, fileType)
		assert.Equal(t, 2, result.Ebook[0].File.ID, fileType)
	}
}

// Under the Kindle preset, a book with no Kindle file reaches the Kindle as
// AZW3 from its EPUB, KePub, or CBZ, a book with an AZW3 or MOBI sends that
// instead, and a book with nothing that reaches a Kindle File Type is not
// delivered.
func TestKindlePreset_DeliversEPUBBooksAsAZW3(t *testing.T) {
	t.Parallel()
	preset := PresetRules(DeviceTypeKindle)
	only := func(fileTypes ...string) *models.Book {
		book := &models.Book{ID: 1}
		for i, fileType := range fileTypes {
			book.Files = append(book.Files, &models.File{ID: i + 1, BookID: 1, FileType: fileType, FileRole: models.FileRoleMain})
		}
		return book
	}
	for _, fileType := range []string{models.FileTypeEPUB, models.FileTypeKePub, models.FileTypeCBZ} {
		result := delivery.Resolve(preset, only(fileType))
		require.Len(t, result.Ebook, 1, fileType)
		assert.Equal(t, models.FileTypeAZW3, result.Ebook[0].DeliveredFileType, fileType)
	}

	result := delivery.Resolve(preset, only(models.FileTypeEPUB, models.FileTypeMOBI))
	require.Len(t, result.Ebook, 1)
	assert.Equal(t, 2, result.Ebook[0].File.ID, "a book's own Kindle file goes before a converted one")
	assert.Equal(t, models.FileTypeMOBI, result.Ebook[0].DeliveredFileType)

	assert.Empty(t, delivery.Resolve(preset, only(models.FileTypePDF)).All())
}

// A custom rule for a Kobo can deliver a Kindle File Type as KePub or EPUB,
// and the editor offers both.
func TestRuleOptions_KoboOffersKindleConversions(t *testing.T) {
	t.Parallel()
	offered := map[string][]string{}
	for _, option := range RuleOptions(DeviceTypeKobo) {
		offered[option.SourceFileType] = option.DeliveredFileTypes
	}
	assert.Equal(t, []string{models.FileTypeEPUB, models.FileTypeKePub}, offered[models.FileTypeAZW3])
	assert.Equal(t, []string{models.FileTypeEPUB, models.FileTypeKePub}, offered[models.FileTypeMOBI])
}

// KOReader opens no audiobook, so its rules editor offers no rule for one.
func TestRuleOptions_KOReaderOffersNoAudiobook(t *testing.T) {
	t.Parallel()
	for _, option := range RuleOptions(DeviceTypeKOReader) {
		assert.False(t, models.IsAudiobookFileType(option.SourceFileType), option.SourceFileType)
	}
}

// CrossPoint and CrossInk open only EPUB, so a book with nothing that
// reaches one isn't delivered, and a comic isn't converted to one unasked:
// a CBZ's pages make an EPUB far larger than the reader handles well.
func TestCrossPointPreset_DeliversOnlyEPUB(t *testing.T) {
	t.Parallel()
	preset := PresetRules(DeviceTypeCrossPoint)
	only := func(fileType string) *models.Book {
		return &models.Book{ID: 1, Files: []*models.File{{ID: 1, BookID: 1, FileType: fileType, FileRole: models.FileRoleMain}}}
	}
	for _, fileType := range []string{models.FileTypeEPUB, models.FileTypeKePub, models.FileTypeAZW3, models.FileTypeMOBI} {
		result := delivery.Resolve(preset, only(fileType))
		require.Len(t, result.Ebook, 1, fileType)
		assert.Equal(t, models.FileTypeEPUB, result.Ebook[0].DeliveredFileType, fileType)
	}
	for _, fileType := range []string{models.FileTypeCBZ, models.FileTypePDF, models.FileTypeM4B} {
		assert.Empty(t, delivery.Resolve(preset, only(fileType)).All(), fileType)
	}
	for _, option := range RuleOptions(DeviceTypeCrossPoint) {
		for _, delivered := range option.DeliveredFileTypes {
			assert.Equal(t, models.FileTypeEPUB, delivered, option.SourceFileType)
		}
	}
}

// CrossInk, CrossPoint's fork, opens the same files and gets the same
// preset.
func TestCrossInkPreset_IsCrossPoints(t *testing.T) {
	t.Parallel()
	assert.Equal(t, PresetRules(DeviceTypeCrossPoint), PresetRules(DeviceTypeCrossInk))
	assert.Equal(t, RuleOptions(DeviceTypeCrossPoint), RuleOptions(DeviceTypeCrossInk))
	assert.Equal(t, "CrossPoint", TypeLabel(DeviceTypeCrossPoint))
	assert.Equal(t, "CrossInk", TypeLabel(DeviceTypeCrossInk))
}

// CrossPoint and CrossInk download over OPDS and sync through KOReader's
// progress sync, with no plugin.
func TestCrossPoint_Connections(t *testing.T) {
	t.Parallel()
	for _, deviceType := range []string{DeviceTypeCrossPoint, DeviceTypeCrossInk} {
		// Both firmwares list the sync server before OPDS Servers, and setup
		// follows their menus.
		assert.Equal(t, []string{ConnectionKOReaderSync, ConnectionOPDS}, (&Device{DeviceType: deviceType}).ConnectionNames(), deviceType)
	}
}

// A Device following the default follows later edits to it, and stops once
// it is customized.
func TestService_Rules_FollowingTracksTheDefault(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	service := NewService(db)
	deliveryService := delivery.NewService(db)
	insertTestUser(t, db, 1, "reader")
	ctx := context.Background()

	device, err := service.Create(ctx, 1, "KOReader", DeviceTypeOPDS)
	require.NoError(t, err)
	edited := []delivery.Rule{rule(models.FileTypeCBZ, models.FileTypeCBZ)}
	_, err = deliveryService.SaveUserDefault(ctx, 1, edited)
	require.NoError(t, err)
	rules, err := service.Rules(ctx, device)
	require.NoError(t, err)
	assert.Equal(t, edited, rules)

	custom := []delivery.Rule{rule(models.FileTypeEPUB, models.FileTypeEPUB)}
	device, err = service.SetRules(ctx, 1, device.ID, RulesModeCustom, custom)
	require.NoError(t, err)
	_, err = deliveryService.SaveUserDefault(ctx, 1, []delivery.Rule{rule(models.FileTypePDF, models.FileTypePDF)})
	require.NoError(t, err)
	rules, err = service.Rules(ctx, device)
	require.NoError(t, err)
	assert.Equal(t, custom, rules)

	// Following again drops the custom list.
	device, err = service.SetRules(ctx, 1, device.ID, RulesModeDefault, nil)
	require.NoError(t, err)
	rules, err = service.Rules(ctx, device)
	require.NoError(t, err)
	assert.Equal(t, []delivery.Rule{rule(models.FileTypePDF, models.FileTypePDF)}, rules)
	var count int
	require.NoError(t, db.NewRaw(`SELECT COUNT(*) FROM device_delivery_rules`).Scan(ctx, &count))
	assert.Zero(t, count, "a following Device keeps no copy")
}

func TestService_SetRules_Refuses(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name       string
		deviceType string
		mode       string
		rules      []delivery.Rule
	}{
		{name: "an empty custom list", deviceType: DeviceTypeOPDS, mode: RulesModeCustom, rules: []delivery.Rule{}},
		{name: "a Kindle rule delivering EPUB", deviceType: DeviceTypeKindle, mode: RulesModeCustom, rules: []delivery.Rule{rule(models.FileTypeAZW3, models.FileTypeAZW3), rule(models.FileTypeEPUB, models.FileTypeEPUB)}},
		{name: "a KOReader rule delivering M4B", deviceType: DeviceTypeKOReader, mode: RulesModeCustom, rules: []delivery.Rule{rule(models.FileTypeEPUB, models.FileTypeEPUB), rule(models.FileTypeM4B, models.FileTypeM4B)}},
		{name: "a Kobo rule delivering CBZ", deviceType: DeviceTypeKobo, mode: RulesModeCustom, rules: []delivery.Rule{rule(models.FileTypeCBZ, models.FileTypeCBZ)}},
		{name: "two rules for one source", deviceType: DeviceTypeBrowser, mode: RulesModeCustom, rules: []delivery.Rule{rule(models.FileTypeCBZ, models.FileTypeCBZ), rule(models.FileTypeCBZ, models.FileTypeEPUB)}},
		{name: "a preset for a type with none", deviceType: DeviceTypeOPDS, mode: RulesModePreset},
		{name: "an unknown mode", deviceType: DeviceTypeOPDS, mode: "sometimes"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			db := testdb.New(t)
			service := NewService(db)
			insertTestUser(t, db, 1, "reader")
			ctx := context.Background()
			device, err := service.Create(ctx, 1, "Device", tc.deviceType)
			require.NoError(t, err)

			_, err = service.SetRules(ctx, 1, device.ID, tc.mode, tc.rules)
			var rulesErr *delivery.RulesError
			require.True(t, errors.As(err, &rulesErr), "got %v", err)
			assert.NotEmpty(t, rulesErr.Reason)

			unchanged, err := service.Retrieve(ctx, 1, device.ID)
			require.NoError(t, err)
			assert.Equal(t, device.DeliveryRulesMode, unchanged.DeliveryRulesMode)
		})
	}
}

// Every type accepts a custom list of the File Types it allows.
func TestService_SetRules_AcceptsAllowedTypes(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	service := NewService(db)
	insertTestUser(t, db, 1, "reader")
	ctx := context.Background()

	for deviceType, rules := range map[string][]delivery.Rule{
		DeviceTypeKobo:     {rule(models.FileTypeEPUB, models.FileTypeEPUB), rule(models.FileTypeCBZ, models.FileTypeKePub)},
		DeviceTypeKindle:   {rule(models.FileTypeMOBI, models.FileTypeMOBI)},
		DeviceTypeKOReader: {rule(models.FileTypeCBZ, models.FileTypeEPUB), rule(models.FileTypePDF, models.FileTypePDF)},
		DeviceTypeOPDS:     {rule(models.FileTypeCBZ, models.FileTypeEPUB), rule(models.FileTypeM4B, models.FileTypeM4B)},
		DeviceTypeBrowser:  {rule(models.FileTypePDF, models.FileTypePDF)},
	} {
		device, err := service.Create(ctx, 1, "Device", deviceType)
		require.NoError(t, err)
		_, err = service.SetRules(ctx, 1, device.ID, RulesModeCustom, rules)
		require.NoError(t, err, deviceType)
	}
}

// Changing a Device's type puts it back on the rules its new type starts
// with, since a custom list may name File Types the new type can't receive.
func TestService_Update_TypeChangeResetsRules(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	service := NewService(db)
	insertTestUser(t, db, 1, "reader")
	ctx := context.Background()

	device, err := service.Create(ctx, 1, "Reader", DeviceTypeBrowser)
	require.NoError(t, err)
	_, err = service.SetRules(ctx, 1, device.ID, RulesModeCustom, []delivery.Rule{rule(models.FileTypeEPUB, models.FileTypeEPUB)})
	require.NoError(t, err)

	kindle := DeviceTypeKindle
	device, err = service.Update(ctx, 1, device.ID, UpdateDeviceOptions{DeviceType: &kindle})
	require.NoError(t, err)
	assert.Equal(t, DeviceTypeKindle, device.DeviceType)
	assert.Equal(t, RulesModePreset, device.DeliveryRulesMode)
	rules, err := service.Rules(ctx, device)
	require.NoError(t, err)
	assert.Equal(t, PresetRules(DeviceTypeKindle), rules)

	browser := DeviceTypeBrowser
	device, err = service.Update(ctx, 1, device.ID, UpdateDeviceOptions{DeviceType: &browser})
	require.NoError(t, err)
	assert.Equal(t, RulesModeDefault, device.DeliveryRulesMode)
}

// A reader moved between CrossPoint and CrossInk opens the same files, so
// its custom rules stay.
func TestService_Update_SwitchingFirmwareKeepsRules(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	service := NewService(db)
	insertTestUser(t, db, 1, "reader")
	ctx := context.Background()

	device, err := service.Create(ctx, 1, "A4", DeviceTypeCrossPoint)
	require.NoError(t, err)
	custom := []delivery.Rule{rule(models.FileTypeEPUB, models.FileTypeEPUB), rule(models.FileTypeCBZ, models.FileTypeEPUB)}
	_, err = service.SetRules(ctx, 1, device.ID, RulesModeCustom, custom)
	require.NoError(t, err)

	crossink := DeviceTypeCrossInk
	device, err = service.Update(ctx, 1, device.ID, UpdateDeviceOptions{DeviceType: &crossink})
	require.NoError(t, err)
	assert.Equal(t, DeviceTypeCrossInk, device.DeviceType)
	assert.Equal(t, RulesModeCustom, device.DeliveryRulesMode)
	rules, err := service.Rules(ctx, device)
	require.NoError(t, err)
	assert.Equal(t, custom, rules)
}

// A custom list saved before its type stopped allowing a File Type, such as
// a KOReader list with an M4B rule, loads without that rule, so the Device
// stops receiving what it can't open without anyone editing the list.
func TestService_Rules_CustomListDropsRulesTheTypeNoLongerAllows(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	service := NewService(db)
	insertTestUser(t, db, 1, "reader")
	ctx := context.Background()
	device, err := service.Create(ctx, 1, "Device", DeviceTypeKOReader)
	require.NoError(t, err)
	device, err = service.SetRules(ctx, 1, device.ID, RulesModeCustom, []delivery.Rule{rule(models.FileTypeEPUB, models.FileTypeEPUB)})
	require.NoError(t, err)
	_, err = db.NewInsert().Model(&DeviceDeliveryRule{
		DeviceID: device.ID, SourceFileType: models.FileTypeM4B, DeliveredFileType: models.FileTypeM4B, Position: 1,
	}).Exec(ctx)
	require.NoError(t, err)

	rules, err := service.Rules(ctx, device)
	require.NoError(t, err)
	assert.Equal(t, []delivery.Rule{rule(models.FileTypeEPUB, models.FileTypeEPUB)}, rules)
}
