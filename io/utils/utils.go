package utils

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/sisoputnfrba/tp-golang/io/globals"
	"github.com/sisoputnfrba/tp-golang/utils/connectionUtils"
)

type SolicitudIO struct {
	PID    int `json:"pid"`
	Tiempo int `json:"tiempo"`
}

func Log(level string, msg string) {
	if globals.ClientConfig.LogLevel == "DEBUG" || level == "INFO" {
		log.Println(msg)
	}
}

// Inicializar configuración de IO
func InicializarIO(configPath string) {
	connectionUtils.ConfigurarLogger("logsIO.log")
	globals.ClientConfig = &globals.Config{}
	err := connectionUtils.IniciarConfiguracion(configPath, globals.ClientConfig)
	if err != nil {
		log.Fatalf("No se pudo cargar la configuración: %s", err.Error())
	}
}

// Realizar Handshake con el Kernel
func RealizarHandshake(nombre string) {
	handshake := connectionUtils.Handshake{
		Identificador: nombre,
		IP:            globals.ClientConfig.IPIO,
		Puerto:        globals.ClientConfig.PortIO,
	}

	log.Println("Enviando handshake al Kernel...")
	if err := connectionUtils.EnviarHandshake(globals.ClientConfig.IPKernel, globals.ClientConfig.PortKernel, handshake); err != nil {
		log.Fatalf("Error enviando handshake: %s", err)
	}
}

func NotificarFinIO(ip string, puerto int, pid int) error {
	mensaje := fmt.Sprintf("IO finalizó para PID %d", pid)
	return connectionUtils.EnviarMensaje(ip, puerto, mensaje)
}

func RecibirMensaje(w http.ResponseWriter, r *http.Request) {
	var solicitud SolicitudIO

	// Intentamos decodificar el JSON recibido en el cuerpo de la solicitud HTTP
	if err := json.NewDecoder(r.Body).Decode(&solicitud); err != nil {
		// En caso de error, respondemos con 400 Bad Request
		http.Error(w, "Error al decodificar la solicitud", http.StatusBadRequest)
		log.Printf("Error al decodificar JSON: %s", err)
		return
	}

	// Log de inicio de I/O
	Log("INFO", fmt.Sprintf("## PID: %d - Inicio de IO - Tiempo: %d ms", solicitud.PID, solicitud.Tiempo))

	// Simulación del tiempo de I/O
	time.Sleep(time.Duration(solicitud.Tiempo) * time.Millisecond)

	// Log de fin de I/O
	Log("INFO", fmt.Sprintf("## PID: %d - Fin de IO", solicitud.PID))

	// Notificación explícita al Kernel
	if err := NotificarFinIO(globals.ClientConfig.IPKernel, globals.ClientConfig.PortKernel, solicitud.PID); err != nil {
		log.Printf("Error notificando fin de IO al Kernel: %s", err)
	}

	// Respuesta de éxito
	respuesta := map[string]string{"status": "OK", "message": "Operación I/O completada"}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(respuesta)
}
