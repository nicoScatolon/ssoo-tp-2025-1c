package connectionUtils

import (
	"bytes"
	//"io"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"

)

// Estructura simple para encapsular un mensaje de texto en formato JSON.
type Mensaje struct {
	Mensaje string `json:"mensaje"`
}

//Eliminé el ConfigurarLogger, cada módulo hará el suyo.

// IniciarConfiguracion abre y decodifica un archivo JSON de configuración
func IniciarConfiguracion(filePath string, config interface{}) error {
	configFile, err := os.Open(filePath)
	if err != nil {
		return err
	}
	defer configFile.Close()

	jsonParser := json.NewDecoder(configFile)
	if err := jsonParser.Decode(config); err != nil {
		return err
	}
	return nil
}

// RecibirMensaje es un handler HTTP para recibir mensajes JSON.
// Decodifica el mensaje y lo imprime en logs. Devuelve estado HTTP 200 si es exitoso,
// y 400 si ocurre un error de decodificación.
func RecibirMensaje(w http.ResponseWriter, r *http.Request) {
	decoder := json.NewDecoder(r.Body)
	var mensaje Mensaje
	err := decoder.Decode(&mensaje)
	if err != nil {
		log.Printf("Error al decodificar mensaje: %s\n", err.Error())
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte("Error al decodificar mensaje"))
		return
	}
	
	log.Println("Se ha establecido una conexion con IO")
	log.Printf("%+v\n", mensaje)

	w.WriteHeader(http.StatusOK)
	w.Write([]byte("ok"))
}

// EnviarMensaje envía un mensaje JSON a una IP y puerto específicos usando HTTP POST.
// Registra en logs si el envío fue exitoso o si ocurrió un error.
func EnviarMensaje(ip string, puerto int, mensajeTxt string) {
	mensaje := Mensaje{Mensaje: mensajeTxt}
	body, err := json.Marshal(mensaje)
	if err != nil {
		log.Printf("error codificando mensaje: %s", err.Error())
	}
	
	url := fmt.Sprintf("http://%s:%d/mensaje", ip, puerto)
	resp, err := http.Post(url, "application/json", bytes.NewBuffer(body))
	if err != nil {
		log.Printf("error enviando mensaje a ip:%s puerto:%d -> %s", ip, puerto, err.Error())
		return
	}
	defer resp.Body.Close()
	log.Printf("respuesta del servidor: %s", resp.Status)

}
