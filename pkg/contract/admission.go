package contract

// Only on the supervisor's private remote connection. No private machine
// key or reusable bearer credential crosses this boundary.
const (
	MethodAdmission  = "client.admission"
	AdmissionBegin   = "begin"
	AdmissionBind    = "bind"
	AdmissionRevoke  = "revoke"
	AdmissionReplace = "replace"
	AdmissionVerify  = "verify"
	AdmissionDisable = "disable"
	AdmissionReset   = "reset"
	AdmissionPending = "pending"
	AdmissionDenied  = "denied"
	AdmissionReady   = "ready"
	AdmissionRetry   = "retry"
)

// States of the computer before it is proved, and the result that says that its external record is gone.
const (
	AdmissionNew     = "new"
	AdmissionResume  = "resume"
	AdmissionWitness = "witness"
	AdmissionRotate  = "rotate"
	AdmissionMissing = "missing"
)

// LineAdmission is issued by the core. It does not carry local archives.
type LineAdmission struct {
	MachineGeneration string `json:"machineGeneration"`
	DeviceGeneration  string `json:"deviceGeneration"`
	Operation         string `json:"operation"`
}

type MachineBinding struct {
	Computer    string `json:"computer"`
	Generation  string `json:"generation"`
	PublicKey   []byte `json:"publicKey"`
	Fingerprint string `json:"fingerprint"`
}

type AdmissionParams struct {
	Device   *DeviceBinding `json:"device,omitempty"`
	Expected *LineAdmission `json:"expected,omitempty"`
	Action   string         `json:"action"`
	Check    string         `json:"check,omitempty"`
	Result   string         `json:"result,omitempty"`
	Machine  MachineBinding `json:"machine"`
}

// ChangesDevice says that the call changes one device and leaves the proof of the computer as it is.
func (p AdmissionParams) ChangesDevice() bool {
	return p.Device != nil && (p.Action == AdmissionBind || p.Action == AdmissionReplace || p.Action == AdmissionRevoke)
}

type AdmissionResult struct {
	State      string `json:"state"`
	Check      string `json:"check,omitempty"`
	Computer   string `json:"computer,omitempty"`
	Generation string `json:"generation,omitempty"`
}

type DeviceBinding struct {
	Device     string `json:"device"`
	Person     string `json:"person"`
	Generation string `json:"generation"`
	PublicKey  []byte `json:"publicKey,omitempty"`
	TokenHash  string `json:"tokenHash"`
	TicketHash string `json:"ticketHash"`
	Legacy     bool   `json:"legacy,omitempty"`
	Operation  string `json:"operation"`
	Invitation string `json:"invitation,omitempty"`
}
