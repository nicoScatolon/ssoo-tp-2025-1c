package globals

type Config struct {
	IPKernel	string `json:"ip_kernel"`
	PortKernel	int	   `json:"port_kernel"`
	PortIO		int    `json:"port_io"`
	IPIO		string `json:"ip_io"`
	LogLevel	string `json:"log_level"`
}

var ClientConfig *Config

type Handshake struct {
	Nombre string `json:"nombre"`
	IP     string `json:"ip"`
	Puerto int    `json:"puerto"`
}

type SolicitudIO struct {
	PID    int `json:"pid"`
	Tiempo int `json:"tiempo"`
}

type Mensaje struct {
	Mensaje string `json:"mensaje"`
}
