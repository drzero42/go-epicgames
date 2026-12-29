package epicgames

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// GameAchievements is what Epic says about the achievements of one game.
// Epic keeps achievements per namespace, which it also calls a sandbox.
type GameAchievements struct {
	ProductID         string `json:"productId"`
	SandboxID         string `json:"sandboxId"`
	TotalAchievements int    `json:"totalAchievements"`
	TotalProductXP    int    `json:"totalProductXP"`
	// PlatinumRarity is the share of players holding the platinum award,
	// which is the award for the whole game.
	PlatinumRarity *Rarity `json:"platinumRarity"`
	// AchievementSets are the sets the achievements are divided into.
	AchievementSets []AchievementSet `json:"achievementSets"`
	// Achievements is every achievement of the game. It is nil when only
	// the totals were asked for.
	Achievements []Achievement `json:"achievements,omitempty"`
}

// AchievementSet is one of the sets a game's achievements are divided into.
type AchievementSet struct {
	AchievementSetID string `json:"achievementSetId"`
	// IsBase is true for the base game's set.
	IsBase            bool `json:"isBase"`
	TotalAchievements int  `json:"totalAchievements"`
	TotalXP           int  `json:"totalXP"`
}

// Rarity is the share of players who hold something, in percent.
type Rarity struct {
	Percent float64 `json:"percent"`
}

// Achievement is one achievement of a game. Its texts are in the locale
// asked for; a hidden achievement has empty locked texts.
type Achievement struct {
	// Name identifies the achievement: a player's record names it by this.
	Name             string `json:"name"`
	SandboxID        string `json:"sandboxId"`
	DeploymentID     string `json:"deploymentId"`
	AchievementSetID string `json:"achievementSetId"`
	IsBase           bool   `json:"isBase"`
	Hidden           bool   `json:"hidden"`

	UnlockedDisplayName string `json:"unlockedDisplayName"`
	LockedDisplayName   string `json:"lockedDisplayName"`
	UnlockedDescription string `json:"unlockedDescription"`
	LockedDescription   string `json:"lockedDescription"`
	FlavorText          string `json:"flavorText"`

	UnlockedIconID   string `json:"unlockedIconId"`
	LockedIconID     string `json:"lockedIconId"`
	UnlockedIconLink string `json:"unlockedIconLink"`
	LockedIconLink   string `json:"lockedIconLink"`

	XP     int              `json:"XP"`
	Tier   *AchievementTier `json:"tier"`
	Rarity *Rarity          `json:"rarity"`
}

// AchievementTier is the tier an achievement's XP puts it in: "bronze",
// "silver" or "gold", as far as seen.
type AchievementTier struct {
	Name     string `json:"name"`
	HexColor string `json:"hexColor"`
	Min      int    `json:"min"`
	Max      int    `json:"max"`
}

const (
	gameTotalsSelection = "productId sandboxId totalAchievements totalProductXP platinumRarity { percent } " +
		"achievementSets { achievementSetId isBase totalAchievements totalXP }"
	gameListSelection = gameTotalsSelection + " achievements { achievement { " +
		"name sandboxId deploymentId achievementSetId isBase hidden " +
		"unlockedDisplayName lockedDisplayName unlockedDescription lockedDescription flavorText " +
		"unlockedIconId lockedIconId unlockedIconLink lockedIconLink " +
		"XP tier { name hexColor min max } rarity { percent } } }"
)

// wireGameAchievements is a game's achievements as Epic sends them: each
// achievement inside an object of its own, and every field null for a game
// without achievements.
type wireGameAchievements struct {
	GameAchievements
	ProductID    *string `json:"productId"`
	Achievements []struct {
		Achievement Achievement `json:"achievement"`
	} `json:"achievements"`
}

// game returns the record, or nil for the all-null record Epic gives for a
// game without achievements.
func (w *wireGameAchievements) game() *GameAchievements {
	if w == nil || w.ProductID == nil {
		return nil
	}
	g := w.GameAchievements
	g.ProductID = *w.ProductID
	if w.Achievements != nil {
		g.Achievements = make([]Achievement, len(w.Achievements))
		for i, a := range w.Achievements {
			g.Achievements[i] = a.Achievement
		}
	}
	return &g
}

// AchievementTotals reads, for each namespace, how many achievements the
// game has and how they are divided into sets, without the achievements
// themselves. It needs no sign-in.
//
// The answer has a key for every namespace Epic answered for. The value is
// nil for a game without achievements, and for a namespace that belongs to
// nothing: Epic answers the two alike. Sixty games go in a request.
//
// When Epic fails for some of the games, those have no key, the rest are
// returned, and the error is [ErrPartial] and holds what Epic said about
// each failure. When a request fails whole, the games of the requests before
// it are returned with the error, which is not [ErrPartial].
func (c *Client) AchievementTotals(ctx context.Context, s SignIn, namespaces []string) (map[string]*GameAchievements, error) {
	// Epic wants a locale with every request for a game's achievements.
	// The totals hold no text, so which one is sent makes no difference.
	return c.gameAchievements(ctx, s, "achievement totals", "en", namespaces, gameTotalsSelection)
}

// Achievements reads everything Epic says about the achievements of each
// namespace's game: the totals, the sets and every achievement, with texts
// in the locale asked for, such as "en" or "de". A locale Epic does not know
// gives English texts. It needs no sign-in.
//
// The answer is as [Client.AchievementTotals] gives it, [ErrPartial]
// included, with the achievements filled in. A request holds 35 games, and its answer can be
// more than a megabyte.
func (c *Client) Achievements(ctx context.Context, s SignIn, locale string, namespaces []string) (map[string]*GameAchievements, error) {
	return c.gameAchievements(ctx, s, "achievements", locale, namespaces, gameListSelection)
}

func (c *Client) gameAchievements(ctx context.Context, s SignIn, name, locale string, namespaces []string, selection string) (map[string]*GameAchievements, error) {
	q := aliased{
		top: "Achievement", field: "productAchievementsRecordBySandbox", shared: "$l: String!",
		decl:      func(i int) string { return fmt.Sprintf("$s%d: String!", i) },
		args:      func(i int) string { return fmt.Sprintf("sandboxId: $s%d, locale: $l", i) },
		selection: selection,
	}
	games := make(map[string]*GameAchievements, len(namespaces))
	err := askEach(ctx, c, call{name: name, signIn: s, needs: needsNothing}, q, len(namespaces), map[string]any{"l": locale},
		func(variables map[string]any, alias, thing int) {
			variables[fmt.Sprintf("s%d", alias)] = namespaces[thing]
		},
		func(thing int, w *wireGameAchievements) { games[namespaces[thing]] = w.game() })
	return games, err
}

// PlayerRecord is a player's progress in one game's achievements.
type PlayerRecord struct {
	EpicAccountID string `json:"epicAccountId"`
	SandboxID     string `json:"sandboxId"`
	// TotalUnlocked is the number of achievements unlocked and TotalXP the
	// sum of their XP. A record can hold nothing: both zero.
	TotalUnlocked int `json:"totalUnlocked"`
	TotalXP       int `json:"totalXP"`
	// AchievementSets has one entry per set the game has, also for a set
	// the player has unlocked nothing in.
	AchievementSets []PlayerAchievementSet `json:"achievementSets"`
	PlayerAwards    []PlayerAward          `json:"playerAwards"`
	// PlayerAchievements holds the achievements the player has unlocked;
	// the locked ones are in the game's list only. It is nil when only the
	// totals were asked for.
	PlayerAchievements []PlayerAchievement `json:"playerAchievements,omitempty"`
}

// PlayerAchievementSet is a player's progress in one set of achievements.
type PlayerAchievementSet struct {
	AchievementSetID string `json:"achievementSetId"`
	IsBase           bool   `json:"isBase"`
	TotalUnlocked    int    `json:"totalUnlocked"`
	TotalXP          int    `json:"totalXP"`
}

// PlayerAward is an award a player holds in a game. No award has been seen
// yet, so the time is kept as Epic sends it.
type PlayerAward struct {
	AwardType        string          `json:"awardType"`
	UnlockedDateTime json.RawMessage `json:"unlockedDateTime"`
	AchievementSetID string          `json:"achievementSetId"`
	EpicAccountID    string          `json:"epicAccountId"`
	SandboxID        string          `json:"sandboxId"`
}

// PlayerAchievement is one achievement in a player's record.
type PlayerAchievement struct {
	// AchievementName is the Name of the [Achievement] in the game's list.
	AchievementName  string     `json:"achievementName"`
	AchievementSetID string     `json:"achievementSetId"`
	IsBase           bool       `json:"isBase"`
	Unlocked         bool       `json:"unlocked"`
	UnlockDate       *time.Time `json:"unlockDate"`
	// Progress is 1 for an unlocked achievement.
	Progress      float64 `json:"progress"`
	XP            int     `json:"XP"`
	EpicAccountID string  `json:"epicAccountId"`
	SandboxID     string  `json:"sandboxId"`
}

const (
	playerTotalsSelection = "epicAccountId sandboxId totalUnlocked totalXP " +
		"achievementSets { achievementSetId isBase totalUnlocked totalXP } " +
		"playerAwards { awardType unlockedDateTime achievementSetId epicAccountId sandboxId }"
	playerListSelection = playerTotalsSelection + " playerAchievements { playerAchievement { " +
		"achievementName achievementSetId isBase unlocked unlockDate progress XP epicAccountId sandboxId } }"
)

// wirePlayerRecord is a player's record as Epic sends it: each achievement
// inside an object of its own.
type wirePlayerRecord struct {
	PlayerRecord
	PlayerAchievements []struct {
		PlayerAchievement PlayerAchievement `json:"playerAchievement"`
	} `json:"playerAchievements"`
}

func (w wirePlayerRecord) record() PlayerRecord {
	r := w.PlayerRecord
	if w.PlayerAchievements != nil {
		r.PlayerAchievements = make([]PlayerAchievement, len(w.PlayerAchievements))
		for i, a := range w.PlayerAchievements {
			r.PlayerAchievements[i] = a.PlayerAchievement
		}
	}
	return r
}

// PlayerAchievementTotals reads the signed-in player's progress in each
// namespace's game without the achievements themselves: how many are
// unlocked, the XP earned, the same per set, and the awards held.
//
// The answer has a key for every namespace Epic answered for. The value is
// nil where the player has no record, which says nothing about whether
// the game was played. Some fifty games go in a request.
//
// When Epic fails for some of the games, those have no key, the rest are
// returned, and the error is [ErrPartial] and holds what Epic said about
// each failure. When a request fails whole, the games of the requests before
// it are returned with the error, which is not [ErrPartial].
//
// Epic gives a record to the player it belongs to only, asked for by the
// sign-in's AccountID: a sign-in without one fails with [ErrUnauthorized],
// without asking Epic. Another player's record is read with
// [Client.ProfileAchievementTotals].
func (c *Client) PlayerAchievementTotals(ctx context.Context, s SignIn, namespaces []string) (map[string][]PlayerRecord, error) {
	return c.playerRecords(ctx, s, "player achievement totals", namespaces, playerTotalsSelection)
}

// PlayerAchievements reads the signed-in player's progress in each
// namespace's game, as [Client.PlayerAchievementTotals] does, with every
// achievement the player has unlocked and when. It needs the sign-in's
// AccountID and fails as that call does, with [ErrPartial] when Epic fails
// for some of the games.
func (c *Client) PlayerAchievements(ctx context.Context, s SignIn, namespaces []string) (map[string][]PlayerRecord, error) {
	return c.playerRecords(ctx, s, "player achievements", namespaces, playerListSelection)
}

// wirePlayerRecords is what Epic answers for one game: the player's records
// in it.
type wirePlayerRecords struct {
	Records []wirePlayerRecord `json:"records"`
}

func (c *Client) playerRecords(ctx context.Context, s SignIn, name string, namespaces []string, selection string) (map[string][]PlayerRecord, error) {
	q := aliased{
		top: "PlayerAchievement", field: "playerAchievementGameRecordsBySandbox", shared: "$a: String!",
		decl:      func(i int) string { return fmt.Sprintf("$s%d: String!", i) },
		args:      func(i int) string { return fmt.Sprintf("epicAccountId: $a, sandboxId: $s%d", i) },
		selection: "records { " + selection + " }",
	}
	records := make(map[string][]PlayerRecord, len(namespaces))
	err := askEach(ctx, c, call{name: name, signIn: s, needs: needsAccountID}, q, len(namespaces), map[string]any{"a": s.AccountID},
		func(variables map[string]any, alias, thing int) {
			variables[fmt.Sprintf("s%d", alias)] = namespaces[thing]
		},
		func(thing int, w *wirePlayerRecords) {
			var recs []PlayerRecord
			if w != nil && w.Records != nil {
				recs = make([]PlayerRecord, len(w.Records))
				for i, r := range w.Records {
					recs[i] = r.record()
				}
			}
			records[namespaces[thing]] = recs
		})
	return records, err
}

// Profile is a player's profile in the store.
type Profile struct {
	EpicAccountID string `json:"epicAccountId"`
	DisplayName   string `json:"displayName"`
	// Avatar holds the addresses of the player's picture in three sizes.
	Avatar *Avatar `json:"avatar"`
	// Privacy is given to the player the profile belongs to only: it is nil
	// when anyone else asks, and when Epic failed to give it.
	Privacy *ProfilePrivacy `json:"privacy"`
}

// Avatar is a player's picture, as addresses of images in three sizes.
type Avatar struct {
	Small  string `json:"small"`
	Medium string `json:"medium"`
	Large  string `json:"large"`
}

// ProfilePrivacy says who may see a player's achievements.
type ProfilePrivacy struct {
	// AccessLevel is "PUBLIC", "FRIENDS" or "FRIENDS_OF_FRIENDS", as far as
	// seen.
	AccessLevel string `json:"accessLevel"`
}

// Profile reads the store profile of any player, by account id. The name
// and picture are given whatever the player's privacy level, and without a
// sign-in too. An account id that belongs to nobody fails with an error
// that is [ErrNotFound].
//
// When the store sends errors beside the profile, what came of it is
// returned with an error that is [ErrPartial] and holds what Epic said about
// each failure. Epic has not been seen to fail for the picture or the
// privacy alone; going by how it answers for the rest of a profile, a piece
// that failed is empty.
func (c *Client) Profile(ctx context.Context, s SignIn, accountID string) (Profile, error) {
	const name = "player profile"
	const query = "query ($id: String!) { PlayerProfile { playerProfile(epicAccountId: $id) { " +
		"epicAccountId displayName avatar { small medium large } privacy { accessLevel } } } }"
	var data struct {
		PlayerProfile struct {
			PlayerProfile *Profile `json:"playerProfile"`
		} `json:"PlayerProfile"`
	}
	entries, err := c.graphql(ctx, call{name: name, signIn: s, needs: needsNothing}, query, map[string]any{"id": accountID}, &data)
	if err != nil {
		return Profile{}, err
	}
	profile := data.PlayerProfile.PlayerProfile
	if profile == nil {
		if len(entries) == 0 {
			return Profile{}, unexpectedAnswer(ServiceStore, name, errors.New("the answer has no profile and no error"))
		}
		return Profile{}, outcome(name, entries, false, nil)
	}
	return *profile, outcome(name, entries, true, nil)
}

// ProfileAchievements is Epic's answer about a player's progress in one
// game, asked through the player's profile. It is one of two things: the
// record, or a message saying why there is none.
type ProfileAchievements struct {
	// Record is the player's record, or nil.
	Record *PlayerRecord
	// Message is Epic's reason when Record is nil, in words only: "Request
	// failed with status code 403" when the player does not let the asker
	// see the record, and "Request failed with status code 404" when the
	// player has no record in the game.
	Message string
}

// ProfileAchievementTotals reads any player's progress in one game without
// the achievements themselves, which is how another player's progress is
// read. Whether Epic gives the record depends on the privacy level the
// player has chosen and on who asks: see [ProfileAchievements]. Without a
// sign-in the asker is nobody the player knows.
//
// The game is named by the ProductID of its [GameAchievements], not by its
// namespace. An account id that belongs to nobody fails with an error that
// is [ErrNotFound].
//
// When the store sends errors, the call returns the error alone, never
// [ErrPartial]: the one time Epic was seen to fail for a field inside the
// record, the whole record was missing.
func (c *Client) ProfileAchievementTotals(ctx context.Context, s SignIn, accountID, productID string) (ProfileAchievements, error) {
	return c.profileAchievements(ctx, s, "profile achievement totals", accountID, productID, playerTotalsSelection)
}

// ProfileAchievements reads any player's progress in one game, as
// [Client.ProfileAchievementTotals] does, with every achievement the player
// has unlocked and when. It fails as that call does, never with
// [ErrPartial].
func (c *Client) ProfileAchievements(ctx context.Context, s SignIn, accountID, productID string) (ProfileAchievements, error) {
	return c.profileAchievements(ctx, s, "profile achievements", accountID, productID, playerListSelection)
}

func (c *Client) profileAchievements(ctx context.Context, s SignIn, name, accountID, productID, selection string) (ProfileAchievements, error) {
	query := "query ($id: String!, $pid: String!) { PlayerProfile { playerProfile(epicAccountId: $id) { " +
		"productAchievements(productId: $pid) { ... on ServiceError { message } " +
		"... on PlayerProductAchievementsResponseSuccess { data { " + selection + " } } } } } }"
	var data struct {
		PlayerProfile struct {
			PlayerProfile *struct {
				ProductAchievements *struct {
					Message string            `json:"message"`
					Data    *wirePlayerRecord `json:"data"`
				} `json:"productAchievements"`
			} `json:"playerProfile"`
		} `json:"PlayerProfile"`
	}
	r := call{name: name, signIn: s, needs: needsNothing}
	entries, err := c.graphql(ctx, r, query, map[string]any{"id": accountID, "pid": productID}, &data)
	if err != nil {
		return ProfileAchievements{}, err
	}
	if len(entries) > 0 {
		// Nothing is kept of a record that came with errors.
		return ProfileAchievements{}, outcome(name, entries, false, nil)
	}
	profile := data.PlayerProfile.PlayerProfile
	if profile == nil || profile.ProductAchievements == nil {
		return ProfileAchievements{}, unexpectedAnswer(ServiceStore, name, errors.New("the answer has no achievements and no error"))
	}
	answer := profile.ProductAchievements
	if answer.Data == nil {
		return ProfileAchievements{Message: answer.Message}, nil
	}
	record := answer.Data.record()
	return ProfileAchievements{Record: &record}, nil
}
