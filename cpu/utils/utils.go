package utils

import (
	//"bytes"
	"encoding/json"
	//"fmt"
	"io"
	"log"
	//"net/http"
	"os"
)

// IniciarConfiguracion carga la configuración desde un archivo JSON
func IniciarConfiguracion(filePath string, config interface{}) error {
	configFile, err := os.Open(filePath)
	if err != nil {
		log.Printf("Error al abrir el archivo de configuración: %v", err)
		return err
	}
	defer configFile.Close()

	jsonParser := json.NewDecoder(configFile)
	err = jsonParser.Decode(config)
	if err != nil {
		log.Printf("Error al decodificar el archivo de configuración: %v", err)
		return err
	}

	return nil
}


// ConfigurarLogger configura el logger para el módulo CPU
func ConfigurarLogger() {
	logFile, err := os.OpenFile("cpu.log", os.O_CREATE|os.O_APPEND|os.O_RDWR, 0666)
	if err != nil {
		log.Fatalf("Error al configurar el logger: %v", err)
	}

	multiWriter := io.MultiWriter(os.Stdout, logFile)
	log.SetOutput(multiWriter)
	log.Println("Logger configurado correctamente")
}
