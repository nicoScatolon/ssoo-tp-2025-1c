package main

import (
	"log"
	"net/http"
	"os"

	"github.com/sisoputnfrba/tp-golang/cpu/globals"
	"github.com/sisoputnfrba/tp-golang/cpu/utils"
	"github.com/sisoputnfrba/tp-golang/utils/connectionUtils"
)

func main() {
	// Verificar que se haya pasado el identificador como argumento
	if len(os.Args) < 2 {
		log.Fatalln("Debe indicar un Identificador CPU.")
	}
	identificadorCPU := os.Args[1]
	globals.IdCPU = identificadorCPU

	utils.IniciarConfiguracionCPU()
	utils.ConfigurarLogger(identificadorCPU)

	puerto := globals.ConfigCPU.PuertoCPU

	log.Println("CPU iniciado")

	mux := http.NewServeMux()

	http.HandleFunc("/dispatch", utils.HandleDispatch)
	mux.HandleFunc("/continuar", utils.HandleContinuar)
	mux.HandleFunc("/interrupt", utils.HandleInterrupt)

	utils.RealizarHandshake(identificadorCPU)

	connectionUtils.LevantarServidorHTTP("CPU", puerto, mux)
}
