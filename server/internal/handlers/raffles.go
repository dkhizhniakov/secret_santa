package handlers

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"secret-santa/internal/models"
	"secret-santa/internal/validator"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type CreateRaffleRequest struct {
	Name        string `json:"name" binding:"required"`
	Description string `json:"description"`
	AvatarURL   string `json:"avatarUrl"` // URL уже загруженного аватара
	Budget      string `json:"budget"`
	EventDate   string `json:"eventDate"`
	IsLocal     bool   `json:"isLocal"`
}

type RaffleResponse struct {
	ID          string           `json:"id"`
	Name        string           `json:"name"`
	Description string           `json:"description"`
	AvatarURL   *string          `json:"avatarUrl"`
	InviteCode  string           `json:"inviteCode"`
	Budget      string           `json:"budget"`
	EventDate   *string          `json:"eventDate"`
	IsDrawn     bool             `json:"isDrawn"`
	IsLocal     bool             `json:"isLocal"`
	IsOwner     bool             `json:"isOwner"`
	OwnerID     string           `json:"ownerId"`
	Members     []MemberResponse `json:"members"`
	CreatedAt   string           `json:"createdAt"`
}

type MemberResponse struct {
	ID              string  `json:"id"`
	UserID          string  `json:"userId"`
	Name            string  `json:"name"`
	AvatarURL       *string `json:"avatarUrl"`
	IsProfileFilled bool    `json:"isProfileFilled"`
}

// Профиль участника в розыгрыше (для обновления своего профиля)
type ParticipantProfileRequest struct {
	Phone          *string `json:"phone"`
	About          *string `json:"about"`
	AddressLine1   *string `json:"address_line1"`
	AddressLine2   *string `json:"address_line2"`
	City           *string `json:"city"`
	Region         *string `json:"region"`
	PostalCode     *string `json:"postal_code"`
	Country        *string `json:"country"`
	AddressLine1En *string `json:"address_line1_en"`
	AddressLine2En *string `json:"address_line2_en"`
	CityEn         *string `json:"city_en"`
	RegionEn       *string `json:"region_en"`
	Wishlist       *string `json:"wishlist"`
	AntiWishlist   *string `json:"anti_wishlist"`
}

// Ответ с профилем участника
type ParticipantProfileResponse struct {
	Name           string  `json:"name"`
	Phone          *string `json:"phone"`
	About          *string `json:"about"`
	AddressLine1   *string `json:"address_line1"`
	AddressLine2   *string `json:"address_line2"`
	City           *string `json:"city"`
	Region         *string `json:"region"`
	PostalCode     *string `json:"postal_code"`
	Country        *string `json:"country"`
	AddressLine1En *string `json:"address_line1_en"`
	AddressLine2En *string `json:"address_line2_en"`
	CityEn         *string `json:"city_en"`
	RegionEn       *string `json:"region_en"`
	Wishlist       *string `json:"wishlist"`
	AntiWishlist   *string `json:"anti_wishlist"`
}

// Полная информация о получателе подарка
type GifteeResponse struct {
	IsLocal        bool    `json:"isLocal"`
	ID             string  `json:"id"`
	Name           string  `json:"name"`
	AvatarURL      *string `json:"avatarUrl"`
	Phone          *string `json:"phone"`
	About          *string `json:"about"`
	AddressLine1   *string `json:"address_line1"`
	AddressLine2   *string `json:"address_line2"`
	City           *string `json:"city"`
	Region         *string `json:"region"`
	PostalCode     *string `json:"postal_code"`
	Country        *string `json:"country"`
	AddressLine1En *string `json:"address_line1_en"`
	AddressLine2En *string `json:"address_line2_en"`
	CityEn         *string `json:"city_en"`
	RegionEn       *string `json:"region_en"`
	Wishlist       *string `json:"wishlist"`
	AntiWishlist   *string `json:"anti_wishlist"`
}

type AssignmentResponse struct {
	ReceiverID   string `json:"receiverId"`
	ReceiverName string `json:"receiverName"`
}

func (h *Handler) GetRaffles(c *gin.Context) {
	userID := c.GetString("userID")
	uid, _ := uuid.Parse(userID)

	var members []models.Member
	h.DB.Where("user_id = ?", uid).Find(&members)

	groupIDs := make([]uuid.UUID, len(members))
	for i, m := range members {
		groupIDs[i] = m.GroupID
	}

	var groups []models.Group
	if len(groupIDs) > 0 {
		h.DB.Preload("Members").Preload("Members.User").Where("id IN ?", groupIDs).Find(&groups)
	}

	response := make([]RaffleResponse, len(groups))
	for i, g := range groups {
		response[i] = h.raffleToResponse(g, uid)
	}

	c.JSON(http.StatusOK, response)
}

// avatarURLPrefix is the exact prefix of URLs returned by the upload endpoint
// (see storage.S3Storage.UploadImage).
func (h *Handler) avatarURLPrefix() string {
	return "https://" + h.cfg.S3Bucket + ".s3." + h.cfg.AWSRegion + ".amazonaws.com/avatars/"
}

// isOwnAvatarURL accepts an empty URL or one pointing to an avatar stored in our bucket.
func (h *Handler) isOwnAvatarURL(u string) bool {
	if u == "" {
		return true
	}
	if h.cfg.S3Bucket == "" || h.cfg.AWSRegion == "" {
		return false
	}
	prefix := h.avatarURLPrefix()
	if !strings.HasPrefix(u, prefix) {
		return false
	}
	name := u[len(prefix):]
	if name == "" || strings.Contains(name, "..") {
		return false
	}
	for _, ch := range name {
		if !(ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' || ch == '-' || ch == '_' || ch == '.') {
			return false
		}
	}
	return true
}

func (h *Handler) CreateRaffle(c *gin.Context) {
	userID := c.GetString("userID")
	uid, _ := uuid.Parse(userID)

	var req CreateRaffleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request data"})
		return
	}

	req.Name = validator.SanitizeString(req.Name)
	req.Description = validator.SanitizeString(req.Description)
	req.Budget = validator.SanitizeString(req.Budget)
	req.AvatarURL = validator.SanitizeString(req.AvatarURL)
	req.EventDate = validator.SanitizeString(req.EventDate)

	if err := validator.ValidateRequiredName("name", req.Name, validator.MaxRaffleNameLength); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Validation failed: " + err.Error()})
		return
	}
	if err := validator.ValidateMultiLine("description", req.Description, validator.MaxRaffleDescriptionLength); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Validation failed: " + err.Error()})
		return
	}
	if err := validator.ValidateSingleLine("budget", req.Budget, validator.MaxBudgetLength); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Validation failed: " + err.Error()})
		return
	}
	if err := validator.ValidateHTTPSURL("avatarUrl", req.AvatarURL); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Validation failed: " + err.Error()})
		return
	}
	if !h.isOwnAvatarURL(req.AvatarURL) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Validation failed: avatarUrl must point to an uploaded avatar"})
		return
	}

	// Parse event date if provided
	var eventDate *time.Time
	if req.EventDate != "" {
		parsed, err := time.Parse("2006-01-02", req.EventDate)
		if err != nil {
			t, err2 := time.Parse(time.RFC3339, req.EventDate)
			if err2 != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "Validation failed: eventDate must be YYYY-MM-DD"})
				return
			}
			parsed = time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
		}
		eventDate = &parsed
	}

	var avatarURL *string
	if req.AvatarURL != "" {
		avatarURL = &req.AvatarURL
	}

	inviteCode, err := generateInviteCode()
	if err != nil {
		log.Printf("CreateRaffle: invite code generation failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create group"})
		return
	}

	group := models.Group{
		Name:        req.Name,
		Description: req.Description,
		AvatarURL:   avatarURL,
		InviteCode:  inviteCode,
		Budget:      req.Budget,
		EventDate:   eventDate,
		IsLocal:     req.IsLocal,
		OwnerID:     uid,
	}

	// Group and its owner-member are created atomically
	err = h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&group).Error; err != nil {
			return err
		}
		return tx.Create(&models.Member{GroupID: group.ID, UserID: uid}).Error
	})
	if err != nil {
		log.Printf("CreateRaffle: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create group"})
		return
	}

	// Reload with members
	h.DB.Preload("Members").Preload("Members.User").First(&group, group.ID)

	c.JSON(http.StatusCreated, h.raffleToResponse(group, uid))
}

func (h *Handler) GetRaffle(c *gin.Context) {
	userID := c.GetString("userID")
	uid, _ := uuid.Parse(userID)

	groupID := c.Param("id")
	gid, err := uuid.Parse(groupID)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid group ID"})
		return
	}

	var group models.Group
	if err := h.DB.Preload("Members").Preload("Members.User").First(&group, gid).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Group not found"})
		return
	}

	// Check if user is member
	isMember := false
	for _, m := range group.Members {
		if m.UserID == uid {
			isMember = true
			break
		}
	}

	if !isMember {
		c.JSON(http.StatusForbidden, gin.H{"error": "You are not a member of this group"})
		return
	}

	c.JSON(http.StatusOK, h.raffleToResponse(group, uid))
}

// apiError is returned from transaction closures to carry an HTTP response.
type apiError struct {
	code int
	msg  string
}

func (e *apiError) Error() string { return e.msg }

func respondTxError(c *gin.Context, op string, err error) {
	var ae *apiError
	if errors.As(err, &ae) {
		c.JSON(ae.code, gin.H{"error": ae.msg})
		return
	}
	log.Printf("%s: %v", op, err)
	c.JSON(http.StatusInternalServerError, gin.H{"error": "Internal server error"})
}

// lockGroup loads the group row with SELECT ... FOR UPDATE inside tx.
func lockGroup(tx *gorm.DB, gid uuid.UUID) (models.Group, error) {
	var group models.Group
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", gid).First(&group).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return group, &apiError{http.StatusNotFound, "Group not found"}
	}
	return group, err
}

func (h *Handler) DeleteRaffle(c *gin.Context) {
	userID := c.GetString("userID")
	uid, _ := uuid.Parse(userID)

	gid, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid group ID"})
		return
	}

	err = h.DB.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		group, err := lockGroup(tx, gid)
		if err != nil {
			return err
		}
		if group.OwnerID != uid {
			return &apiError{http.StatusForbidden, "Only owner can delete the group"}
		}

		// FK order: messages, exclusions (-> members), assignments, members, group
		if err := tx.Where("group_id = ?", gid).Delete(&models.Message{}).Error; err != nil {
			return err
		}
		if err := tx.Where("group_id = ?", gid).Delete(&models.Exclusion{}).Error; err != nil {
			return err
		}
		if err := tx.Where("group_id = ?", gid).Delete(&models.Assignment{}).Error; err != nil {
			return err
		}
		if err := tx.Where("group_id = ?", gid).Delete(&models.Member{}).Error; err != nil {
			return err
		}
		res := tx.Where("id = ?", gid).Delete(&models.Group{})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return &apiError{http.StatusNotFound, "Group not found"}
		}
		return nil
	})
	if err != nil {
		respondTxError(c, "DeleteRaffle", err)
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "Group deleted"})
}

func (h *Handler) RemoveMember(c *gin.Context) {
	userID := c.GetString("userID")
	uid, _ := uuid.Parse(userID)

	gid, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid group ID"})
		return
	}
	mid, err := uuid.Parse(c.Param("memberId"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid member ID"})
		return
	}

	err = h.DB.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		group, err := lockGroup(tx, gid)
		if err != nil {
			return err
		}
		if group.OwnerID != uid {
			return &apiError{http.StatusForbidden, "Only owner can remove members"}
		}
		if group.IsDrawn {
			return &apiError{http.StatusBadRequest, "Cannot remove members after draw"}
		}

		var member models.Member
		if err := tx.Where("id = ? AND group_id = ?", mid, gid).First(&member).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return &apiError{http.StatusNotFound, "Member not found"}
			}
			return err
		}
		if member.UserID == group.OwnerID {
			return &apiError{http.StatusBadRequest, "Cannot remove the owner"}
		}

		if err := tx.Where("group_id = ? AND (participant_a = ? OR participant_b = ?)", gid, mid, mid).
			Delete(&models.Exclusion{}).Error; err != nil {
			return err
		}
		return tx.Delete(&member).Error
	})
	if err != nil {
		respondTxError(c, "RemoveMember", err)
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "Member removed"})
}

func (h *Handler) JoinRaffle(c *gin.Context) {
	userID := c.GetString("userID")
	uid, _ := uuid.Parse(userID)

	idOrCode := c.Param("id")
	if len(idOrCode) > 64 {
		c.JSON(http.StatusNotFound, gin.H{"error": "Group not found"})
		return
	}

	// Try to find by ID or invite code (old 8-char and new codes both work)
	db := h.DB.WithContext(c.Request.Context())
	var found models.Group
	if gid, err := uuid.Parse(idOrCode); err == nil {
		db.Select("id").First(&found, "id = ?", gid)
	}
	if found.ID == uuid.Nil {
		if err := db.Select("id").Where("invite_code = ?", idOrCode).First(&found).Error; err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "Group not found"})
			return
		}
	}

	var group models.Group
	err := db.Transaction(func(tx *gorm.DB) error {
		// Serialise concurrent joins on the group row
		g, err := lockGroup(tx, found.ID)
		if err != nil {
			return err
		}
		group = g

		if group.IsDrawn {
			return &apiError{http.StatusBadRequest, "Cannot join, names already drawn"}
		}

		var count int64
		if err := tx.Model(&models.Member{}).Where("group_id = ? AND user_id = ?", group.ID, uid).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return errAlreadyMember
		}

		// Копируем профиль из UserProfile (если есть)
		member := models.Member{GroupID: group.ID, UserID: uid}
		var userProfile models.UserProfile
		if err := tx.Where("user_id = ?", uid).First(&userProfile).Error; err == nil {
			member.Phone = userProfile.Phone
			member.About = userProfile.About
			member.AddressLine1 = userProfile.AddressLine1
			member.AddressLine2 = userProfile.AddressLine2
			member.City = userProfile.City
			member.Region = userProfile.Region
			member.PostalCode = userProfile.PostalCode
			member.Country = userProfile.Country
			member.AddressLine1En = userProfile.AddressLine1En
			member.AddressLine2En = userProfile.AddressLine2En
			member.CityEn = userProfile.CityEn
			member.RegionEn = userProfile.RegionEn
			member.Wishlist = userProfile.Wishlist
			member.AntiWishlist = userProfile.AntiWishlist
			if group.IsLocal {
				clearContactFields(&member)
			}
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		return tx.Create(&member).Error
	})
	if errors.Is(err, errAlreadyMember) {
		c.JSON(http.StatusConflict, gin.H{
			"error":     "You are already a member",
			"raffle_id": group.ID.String(),
		})
		return
	}
	if err != nil {
		respondTxError(c, "JoinRaffle", err)
		return
	}

	// Reload group with members
	db.Preload("Members").Preload("Members.User").First(&group, group.ID)

	c.JSON(http.StatusOK, h.raffleToResponse(group, uid))
}

var errAlreadyMember = errors.New("already a member")

// clearContactFields removes phone and all address fields from a member.
// Local (in-person) raffles never store or expose contact details.
func clearContactFields(m *models.Member) {
	m.Phone = nil
	m.AddressLine1, m.AddressLine2, m.City, m.Region, m.PostalCode, m.Country = nil, nil, nil, nil, nil, nil
	m.AddressLine1En, m.AddressLine2En, m.CityEn, m.RegionEn = nil, nil, nil, nil
}

func (h *Handler) DrawNames(c *gin.Context) {
	userID := c.GetString("userID")
	uid, _ := uuid.Parse(userID)

	gid, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid group ID"})
		return
	}

	err = h.DB.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		group, err := lockGroup(tx, gid)
		if err != nil {
			return err
		}
		if group.OwnerID != uid {
			return &apiError{http.StatusForbidden, "Only owner can draw names"}
		}
		// Re-checked under the row lock: a concurrent draw has already committed
		if group.IsDrawn {
			return &apiError{http.StatusBadRequest, "Names already drawn"}
		}

		var members []models.Member
		if err := tx.Where("group_id = ?", gid).Find(&members).Error; err != nil {
			return err
		}
		if len(members) < 3 {
			return &apiError{http.StatusBadRequest, "Need at least 3 members to draw"}
		}
		for _, m := range members {
			if !isProfileFilled(m, group.IsLocal) {
				return &apiError{http.StatusBadRequest, "All participants must fill their profiles before drawing"}
			}
		}

		var exclusions []models.Exclusion
		if err := tx.Where("group_id = ?", gid).Find(&exclusions).Error; err != nil {
			return err
		}

		// Build exclusion map (bidirectional)
		exclusionMap := make(map[uuid.UUID]map[uuid.UUID]bool)
		for _, excl := range exclusions {
			if exclusionMap[excl.ParticipantA] == nil {
				exclusionMap[excl.ParticipantA] = make(map[uuid.UUID]bool)
			}
			if exclusionMap[excl.ParticipantB] == nil {
				exclusionMap[excl.ParticipantB] = make(map[uuid.UUID]bool)
			}
			exclusionMap[excl.ParticipantA][excl.ParticipantB] = true
			exclusionMap[excl.ParticipantB][excl.ParticipantA] = true
		}

		memberIDs := make([]uuid.UUID, len(members))
		memberByID := make(map[uuid.UUID]models.Member, len(members))
		for i, m := range members {
			memberIDs[i] = m.ID
			memberByID[m.ID] = m
		}

		assignments := derangementWithExclusions(memberIDs, exclusionMap)
		if assignments == nil {
			return &apiError{http.StatusBadRequest, "Cannot find valid assignment with current exclusions. Try removing some exclusions."}
		}

		// Clear any stale assignment rows so both representations stay consistent
		if err := tx.Where("group_id = ?", gid).Delete(&models.Assignment{}).Error; err != nil {
			return err
		}

		// Batched writes: one UPDATE ... FROM (VALUES ...) for members, one batched INSERT for the
		// Assignment table (GetMyAssignment reads it).
		rows := make([]models.Assignment, 0, len(assignments))
		args := make([]interface{}, 0, len(assignments)*2)
		placeholders := make([]string, 0, len(assignments))
		for giverID, gifteeID := range assignments {
			rows = append(rows, models.Assignment{
				GroupID:    gid,
				GiverID:    memberByID[giverID].UserID,
				ReceiverID: memberByID[gifteeID].UserID,
			})
			placeholders = append(placeholders, "(?::uuid, ?::uuid)")
			args = append(args, giverID.String(), gifteeID.String())
		}
		args = append(args, gid.String())
		if err := tx.Exec(
			"UPDATE members SET giftee_id = v.giftee_id, updated_at = NOW() FROM (VALUES "+strings.Join(placeholders, ", ")+
				") AS v(id, giftee_id) WHERE members.id = v.id AND members.group_id = ?::uuid",
			args...,
		).Error; err != nil {
			return err
		}
		if err := tx.CreateInBatches(&rows, 100).Error; err != nil {
			return err
		}

		return tx.Model(&models.Group{}).Where("id = ?", gid).Update("is_drawn", true).Error
	})
	if err != nil {
		respondTxError(c, "DrawNames", err)
		return
	}

	var group models.Group
	if err := h.DB.Preload("Members").Preload("Members.User").First(&group, gid).Error; err != nil {
		log.Printf("DrawNames reload: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Internal server error"})
		return
	}

	c.JSON(http.StatusOK, h.raffleToResponse(group, uid))
}

func (h *Handler) GetMyAssignment(c *gin.Context) {
	userID := c.GetString("userID")
	uid, _ := uuid.Parse(userID)

	groupID := c.Param("id")
	gid, err := uuid.Parse(groupID)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid group ID"})
		return
	}

	var assignment models.Assignment
	if err := h.DB.Preload("Receiver").Where("group_id = ? AND giver_id = ?", gid, uid).First(&assignment).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "No assignment found"})
		return
	}

	c.JSON(http.StatusOK, AssignmentResponse{
		ReceiverID:   assignment.ReceiverID.String(),
		ReceiverName: assignment.Receiver.Name,
	})
}

// isProfileFilled проверяет, заполнен ли профиль участника
func isProfileFilled(m models.Member, isLocal bool) bool {
	// Очный розыгрыш: от участников ничего не требуется
	if isLocal {
		return true
	}
	// Считаем профиль заполненным, если есть хотя бы одно из ключевых полей
	hasAddress := m.AddressLine1 != nil && *m.AddressLine1 != "" &&
		m.City != nil && *m.City != "" &&
		m.Country != nil && *m.Country != ""
	hasWishlist := m.Wishlist != nil && *m.Wishlist != ""

	return hasAddress || hasWishlist
}

func (h *Handler) raffleToResponse(g models.Group, currentUserID uuid.UUID) RaffleResponse {
	members := make([]MemberResponse, len(g.Members))
	for i, m := range g.Members {
		members[i] = MemberResponse{
			ID:              m.ID.String(),
			UserID:          m.UserID.String(),
			Name:            m.User.Name,
			AvatarURL:       m.User.AvatarURL,
			IsProfileFilled: isProfileFilled(m, g.IsLocal),
		}
	}

	var eventDate *string
	if g.EventDate != nil {
		formatted := g.EventDate.Format("2006-01-02")
		eventDate = &formatted
	}

	return RaffleResponse{
		ID:          g.ID.String(),
		Name:        g.Name,
		Description: g.Description,
		AvatarURL:   g.AvatarURL,
		InviteCode:  g.InviteCode,
		Budget:      g.Budget,
		EventDate:   eventDate,
		IsDrawn:     g.IsDrawn,
		IsLocal:     g.IsLocal,
		IsOwner:     g.OwnerID == currentUserID,
		OwnerID:     g.OwnerID.String(),
		Members:     members,
		CreatedAt:   g.CreatedAt.Format(time.RFC3339),
	}
}

// GetMyProfile - получить свой профиль в конкретном розыгрыше
func (h *Handler) GetMyProfile(c *gin.Context) {
	userID := c.GetString("userID")
	uid, _ := uuid.Parse(userID)
	raffleID := c.Param("id")
	rid, err := uuid.Parse(raffleID)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid raffle ID"})
		return
	}

	// Найти участника
	var member models.Member
	if err := h.DB.Preload("User").Where("group_id = ? AND user_id = ?", rid, uid).First(&member).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "You are not a member of this raffle"})
		return
	}

	response := ParticipantProfileResponse{
		Name:           member.User.Name,
		Phone:          member.Phone,
		About:          member.About,
		AddressLine1:   member.AddressLine1,
		AddressLine2:   member.AddressLine2,
		City:           member.City,
		Region:         member.Region,
		PostalCode:     member.PostalCode,
		Country:        member.Country,
		AddressLine1En: member.AddressLine1En,
		AddressLine2En: member.AddressLine2En,
		CityEn:         member.CityEn,
		RegionEn:       member.RegionEn,
		Wishlist:       member.Wishlist,
		AntiWishlist:   member.AntiWishlist,
	}

	c.JSON(http.StatusOK, response)
}

// UpdateMyProfile - обновить профиль участника в конкретном розыгрыше
func (h *Handler) UpdateMyProfile(c *gin.Context) {
	userID := c.GetString("userID")
	uid, _ := uuid.Parse(userID)
	raffleID := c.Param("id")
	rid, err := uuid.Parse(raffleID)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid raffle ID"})
		return
	}

	var req ParticipantProfileRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}

	// Валидация и нормализация
	pdata := make(map[string]string)
	fields := map[string]**string{
		"phone": &req.Phone, "about": &req.About,
		"address_line1": &req.AddressLine1, "address_line2": &req.AddressLine2,
		"city": &req.City, "region": &req.Region, "postal_code": &req.PostalCode, "country": &req.Country,
		"address_line1_en": &req.AddressLine1En, "address_line2_en": &req.AddressLine2En,
		"city_en": &req.CityEn, "region_en": &req.RegionEn,
		"wishlist": &req.Wishlist, "anti_wishlist": &req.AntiWishlist,
	}
	for k, pp := range fields {
		if *pp != nil {
			clean := validator.SanitizeString(**pp)
			*pp = &clean
			pdata[k] = clean
		}
	}
	if err := validator.ValidateProfileData(pdata); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Validation failed: " + err.Error()})
		return
	}

	// Найти участника
	var member models.Member
	if err := h.DB.Where("group_id = ? AND user_id = ?", rid, uid).First(&member).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "You are not a member of this raffle"})
		return
	}

	var grp models.Group
	if err := h.DB.Select("id", "is_local").First(&grp, "id = ?", rid).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Raffle not found"})
		return
	}

	// Обновить профиль
	member.Phone = req.Phone
	member.About = req.About
	member.AddressLine1 = req.AddressLine1
	member.AddressLine2 = req.AddressLine2
	member.City = req.City
	member.Region = req.Region
	member.PostalCode = req.PostalCode
	member.Country = req.Country
	member.AddressLine1En = req.AddressLine1En
	member.AddressLine2En = req.AddressLine2En
	member.CityEn = req.CityEn
	member.RegionEn = req.RegionEn
	member.Wishlist = req.Wishlist
	member.AntiWishlist = req.AntiWishlist
	if grp.IsLocal {
		clearContactFields(&member)
	}

	if err := h.DB.Save(&member).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update profile"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "Profile updated"})
}

// GetMyGiftee - получить информацию о моем получателе (после жеребьевки)
func (h *Handler) GetMyGiftee(c *gin.Context) {
	userID := c.GetString("userID")
	uid, _ := uuid.Parse(userID)
	raffleID := c.Param("id")
	rid, err := uuid.Parse(raffleID)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid raffle ID"})
		return
	}

	// Проверить что розыгрыш проведен
	var group models.Group
	if err := h.DB.First(&group, rid).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Raffle not found"})
		return
	}

	if !group.IsDrawn {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Draw not yet conducted"})
		return
	}

	// Найти участника
	var member models.Member
	if err := h.DB.Where("group_id = ? AND user_id = ?", rid, uid).First(&member).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "You are not a member of this raffle"})
		return
	}

	// Проверить что есть получатель
	if member.GifteeID == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "No giftee assigned"})
		return
	}

	// Загрузить получателя с его User
	var giftee models.Member
	if err := h.DB.Preload("User").First(&giftee, *member.GifteeID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Giftee not found"})
		return
	}

	if group.IsLocal {
		clearContactFields(&giftee)
	}

	response := GifteeResponse{
		IsLocal:        group.IsLocal,
		ID:             giftee.ID.String(),
		Name:           giftee.User.Name,
		AvatarURL:      giftee.User.AvatarURL,
		Phone:          giftee.Phone,
		About:          giftee.About,
		AddressLine1:   giftee.AddressLine1,
		AddressLine2:   giftee.AddressLine2,
		City:           giftee.City,
		Region:         giftee.Region,
		PostalCode:     giftee.PostalCode,
		Country:        giftee.Country,
		AddressLine1En: giftee.AddressLine1En,
		AddressLine2En: giftee.AddressLine2En,
		CityEn:         giftee.CityEn,
		RegionEn:       giftee.RegionEn,
		Wishlist:       giftee.Wishlist,
		AntiWishlist:   giftee.AntiWishlist,
	}

	c.JSON(http.StatusOK, response)
}

// generateInviteCode returns a 96-bit random code (24 hex chars). Older 8-hex codes
// remain valid since join does a plain lookup by invite_code.
func generateInviteCode() (string, error) {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
