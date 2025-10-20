export namespace backend {
	
	export class Student {
	    id: number;
	    name: string;
	    dept: string;
	    score: number;
	
	    static createFrom(source: any = {}) {
	        return new Student(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.dept = source["dept"];
	        this.score = source["score"];
	    }
	}

}

