package com.example.perf.scenarios

import io.gatling.core.Predef._
import io.gatling.core.structure.{ChainBuilder, ScenarioBuilder}
import com.example.perf.cases._

object HttpbinOrgScenario {
  def apply(): ScenarioBuilder = new HttpbinOrgScenario().scn
}

class HttpbinOrgScenario {

  val chain: ChainBuilder = exec(HttpbinOrgActions.getGet)

  val scn: ScenarioBuilder = scenario("HttpbinOrg Scenario")
    .exec(chain)

}
