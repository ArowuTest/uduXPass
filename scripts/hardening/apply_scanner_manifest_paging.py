from pathlib import Path


def replace_once(path: str, old: str, new: str) -> None:
    file = Path(path)
    text = file.read_text()
    count = text.count(old)
    if count != 1:
        raise SystemExit(f"{path}: expected one match, found {count}: {old[:120]!r}")
    file.write_text(text.replace(old, new, 1))


path = "backend/internal/interfaces/http/handlers/scanner_handler.go"
old_manifest = '''// GetEventManifest returns the offline-validation manifest for an assigned event:
// the RSA public key (so the device can verify ticket QR JWT signatures offline) and a
// lightweight list of the event's tickets with their current status. The scanner
// pre-downloads this when a session starts so it can validate tickets if the network drops.
func (h *ScannerHandler) GetEventManifest(c *gin.Context) {
\tscannerID, exists := c.Get("scanner_id")
\tif !exists {
\t\tc.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "Scanner not authenticated"})
\t\treturn
\t}

\teventID, err := uuid.Parse(c.Param("eventId"))
\tif err != nil {
\t\tc.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Invalid event ID format"})
\t\treturn
\t}

\t// Authorization: the scanner must be assigned to this event.
\tassigned, err := h.repoManager.ScannerUsers().GetAssignedEvents(c.Request.Context(), scannerID.(uuid.UUID))
\tif err != nil {
\t\tc.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "Failed to check event assignment"})
\t\treturn
\t}
\tisAssigned := false
\tfor _, e := range assigned {
\t\tif e.EventID == eventID {
\t\t\tisAssigned = true
\t\t\tbreak
\t\t}
\t}
\tif !isAssigned {
\t\tc.JSON(http.StatusForbidden, gin.H{"success": false, "message": "Scanner is not assigned to this event"})
\t\treturn
\t}

\ttype manifestTicket struct {
\t\tTicketID     string `json:"ticket_id"`
\t\tSerialNumber string `json:"serial_number"`
\t\tStatus       string `json:"status"`
\t}
\ttickets := make([]manifestTicket, 0)
\tconst pageSize = 500
\tfor page := 1; ; page++ {
\t\tfilter := repositories.TicketFilter{}
\t\tfilter.Page = page
\t\tfilter.Limit = pageSize
\t\tlist, _, ferr := h.repoManager.Tickets().GetByEvent(c.Request.Context(), eventID, filter)
\t\tif ferr != nil {
\t\t\tc.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "Failed to load tickets"})
\t\t\treturn
\t\t}
\t\tfor _, t := range list {
\t\t\ttickets = append(tickets, manifestTicket{
\t\t\t\tTicketID:     t.ID.String(),
\t\t\t\tSerialNumber: t.SerialNumber,
\t\t\t\tStatus:       string(t.Status),
\t\t\t})
\t\t}
\t\tif len(list) < pageSize {
\t\t\tbreak
\t\t}
\t}

\t// Public key actually in use (derived from the configured signer); fall back to the
\t// env var for setups that provide the public key directly.
\tpublicKey := h.scannerService.TicketPublicKeyPEM()
\tif publicKey == "" {
\t\tpublicKey = os.Getenv("TICKET_JWT_PUBLIC_KEY_PEM")
\t}

\tc.JSON(http.StatusOK, gin.H{
\t\t"success": true,
\t\t"data": gin.H{
\t\t\t"event_id":       eventID.String(),
\t\t\t"public_key_pem": publicKey,
\t\t\t"tickets":        tickets,
\t\t\t"generated_at":   time.Now().UTC(),
\t\t},
\t})
}
'''
new_manifest = '''// GetEventManifest returns one bounded page of an assigned event's offline
// validation manifest. The PWA stages pages in IndexedDB and activates the new
// snapshot only after every page is present, avoiding one unbounded response and
// preserving the previous complete cache if a download fails midway.
func (h *ScannerHandler) GetEventManifest(c *gin.Context) {
\tscannerID, exists := c.Get("scanner_id")
\tif !exists {
\t\tc.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "Scanner not authenticated"})
\t\treturn
\t}

\teventID, err := uuid.Parse(c.Param("eventId"))
\tif err != nil {
\t\tc.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Invalid event ID format"})
\t\treturn
\t}

\tassigned, err := h.repoManager.ScannerUsers().GetAssignedEvents(c.Request.Context(), scannerID.(uuid.UUID))
\tif err != nil {
\t\tc.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "Failed to check event assignment"})
\t\treturn
\t}
\tisAssigned := false
\tfor _, event := range assigned {
\t\tif event.EventID == eventID {
\t\t\tisAssigned = true
\t\t\tbreak
\t\t}
\t}
\tif !isAssigned {
\t\tc.JSON(http.StatusForbidden, gin.H{"success": false, "message": "Scanner is not assigned to this event"})
\t\treturn
\t}

\tpage, pageErr := strconv.Atoi(c.DefaultQuery("page", "1"))
\tlimit, limitErr := strconv.Atoi(c.DefaultQuery("limit", "2000"))
\tif pageErr != nil || page < 1 || limitErr != nil || limit < 1 || limit > 5000 {
\t\tc.JSON(http.StatusBadRequest, gin.H{
\t\t\t"success": false,
\t\t\t"message": "page must be at least 1 and limit must be between 1 and 5000",
\t\t})
\t\treturn
\t}

\ttype manifestTicket struct {
\t\tTicketID     string `json:"ticket_id"`
\t\tSerialNumber string `json:"serial_number"`
\t\tStatus       string `json:"status"`
\t}
\tfilter := repositories.TicketFilter{BaseFilter: repositories.BaseFilter{Page: page, Limit: limit}}
\tlist, pagination, err := h.repoManager.Tickets().GetByEvent(c.Request.Context(), eventID, filter)
\tif err != nil {
\t\tc.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "Failed to load tickets"})
\t\treturn
\t}
\tif pagination == nil {
\t\tpagination = repositories.NewPaginationResult(page, limit, len(list))
\t}
\ttickets := make([]manifestTicket, 0, len(list))
\tfor _, ticket := range list {
\t\ttickets = append(tickets, manifestTicket{
\t\t\tTicketID:     ticket.ID.String(),
\t\t\tSerialNumber: ticket.SerialNumber,
\t\t\tStatus:       string(ticket.Status),
\t\t})
\t}

\tpublicKey := h.scannerService.TicketPublicKeyPEM()
\tif publicKey == "" {
\t\tpublicKey = os.Getenv("TICKET_JWT_PUBLIC_KEY_PEM")
\t}
\tif strings.TrimSpace(publicKey) == "" {
\t\tc.JSON(http.StatusServiceUnavailable, gin.H{"success": false, "message": "Offline ticket verification is not configured"})
\t\treturn
\t}

\tc.Header("Cache-Control", "no-store")
\tc.JSON(http.StatusOK, gin.H{
\t\t"success": true,
\t\t"data": gin.H{
\t\t\t"event_id":       eventID.String(),
\t\t\t"public_key_pem": publicKey,
\t\t\t"tickets":        tickets,
\t\t\t"generated_at":   time.Now().UTC(),
\t\t\t"page":           pagination.Page,
\t\t\t"limit":          pagination.Limit,
\t\t\t"total":          pagination.Total,
\t\t\t"total_pages":    pagination.TotalPages,
\t\t\t"has_next":       pagination.HasNext,
\t\t},
\t})
}
'''
replace_once(path, old_manifest, new_manifest)

old_batch = '''\tif err := c.ShouldBindJSON(&req); err != nil {
\t\tc.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Invalid request format", "error": err.Error()})
\t\treturn
\t}

\t// Offline validations attach to the scanner's current session for the audit FK.'''
new_batch = '''\tif err := c.ShouldBindJSON(&req); err != nil {
\t\tc.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Invalid request format", "error": err.Error()})
\t\treturn
\t}
\tif len(req.Validations) == 0 || len(req.Validations) > 200 {
\t\tc.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "validations must contain between 1 and 200 items"})
\t\treturn
\t}

\t// Offline validations attach to the scanner's current session for the audit FK.'''
replace_once(path, old_batch, new_batch)

old_loop = '''\tfor _, item := range req.Validations {
\t\teventID, perr := uuid.Parse(item.EventID)'''
new_loop = '''\tfor _, item := range req.Validations {
\t\tif len(item.ClientValidationID) > 128 || len(item.TicketCode) > 8192 || (item.Notes != nil && len(*item.Notes) > 500) {
\t\t\tresults = append(results, itemResult{item.ClientValidationID, false, false, "validation item exceeds permitted size"})
\t\t\tcontinue
\t\t}
\t\teventID, perr := uuid.Parse(item.EventID)'''
replace_once(path, old_loop, new_loop)
