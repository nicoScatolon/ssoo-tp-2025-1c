package globals

type Config struct {
	IPKernel	string `json:"ip_kernel"`
	PortKernel	int	   `json:"port_kernel"`
	PortIO		int    `json:"port_io"`
	IPIO		string `json:"ip_io"`
	LogLevel	string `json:"log_level"`
}

var ClientConfig *Config





